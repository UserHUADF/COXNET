package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"research-agent/internal/executor"
)

const (
	traceWindow      = 500
	traceLineLimit   = 1 << 20
	traceReplayBytes = 8 << 20
)

// TraceEvent is the only payload stored or served by the trace subsystem.
// Executor events can carry prompts, private reasoning, credentials in tool
// arguments and output, and session identifiers. Keep those out of this type.
type TraceEvent struct {
	Kind         executor.EventKind `json:"kind"`
	Timestamp    time.Time          `json:"timestamp,omitzero"`
	ToolName     string             `json:"toolName,omitempty"`
	ExitCode     *int               `json:"exitCode,omitempty"`
	TurnNumber   int                `json:"turnNumber,omitempty"`
	InputTokens  int                `json:"inputTokens,omitempty"`
	CachedTokens int                `json:"cachedTokens,omitempty"`
	OutputTokens int                `json:"outputTokens,omitempty"`
	DurationMs   int64              `json:"durationMs,omitempty"`
	IsError      bool               `json:"isError,omitempty"`
}

type TraceEntry struct {
	Seq    int        `json:"seq"`
	TaskID string     `json:"taskId"`
	Engine string     `json:"engine,omitempty"`
	Role   string     `json:"role,omitempty"`
	Event  TraceEvent `json:"event"`
}

func traceRoute(engine, role string) (string, string) {
	if !executor.ValidEngineKind(executor.EngineKind(engine)) {
		engine = ""
	}
	if !executor.ValidRoleOrSlot(executor.Role(role)) {
		role = ""
	}
	return engine, role
}

// Apply the same allowlist before assigning a live sequence number and when
// reading pre-existing logs. A past task may have gaps from now-hidden events.
func (e *TraceEvent) normalize() bool {
	switch e.Kind {
	case executor.EventSessionInit, executor.EventToolCall, executor.EventToolResult,
		executor.EventPeerCritic, executor.EventGateRepair, executor.EventUsageDone:
	default:
		return false
	}
	switch e.ToolName {
	case "command_execution", "file_change", "web_search", "consult_peer_reviewer",
		"Read", "Write", "Edit", "MultiEdit", "Bash", "Glob", "Grep", "WebSearch", "WebFetch", "TodoWrite", "MCP":
	default:
		if strings.HasPrefix(e.ToolName, "mcp__") {
			e.ToolName = "MCP"
		} else {
			e.ToolName = ""
		}
	}
	return true
}

type activeTraceStream struct {
	mu      sync.Mutex
	active  bool
	engine  string
	role    string
	seq     int
	events  []TraceEntry
	changed chan struct{}
}

type executorTraceHub struct {
	mu      sync.Mutex
	streams map[string]*activeTraceStream
}

func traceStreamKey(projectID, taskID string) string {
	return strings.TrimSpace(projectID) + "/" + strings.TrimSpace(taskID)
}

func (s *Store) traceLogFilePath(projectID, taskID string) string {
	dataRoot := filepath.Dir(s.objectsDir)
	safeProj := sanitizePathToken(projectID)
	safeTask := sanitizePathToken(taskID)
	return filepath.Join(dataRoot, "traces", safeProj, safeTask+".jsonl")
}

func sanitizePathToken(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

func (s *Store) traceStream(projectID, taskID string) *activeTraceStream {
	s.traceHub.mu.Lock()
	defer s.traceHub.mu.Unlock()
	return s.traceHub.streams[traceStreamKey(projectID, taskID)]
}

func (s *Store) BeginTaskTrace(projectID, taskID, engine, role string) {
	if s == nil || taskID == "" {
		return
	}
	engine, role = traceRoute(engine, role)
	key := traceStreamKey(projectID, taskID)
	s.traceHub.mu.Lock()
	if s.traceHub.streams == nil {
		s.traceHub.streams = make(map[string]*activeTraceStream)
	}
	if st := s.traceHub.streams[key]; st != nil {
		// A review and its revisions share one stream but may use different engines.
		st.mu.Lock()
		s.traceHub.mu.Unlock()
		st.engine, st.role = engine, role
		st.mu.Unlock()
		return
	}
	st := &activeTraceStream{active: true, engine: engine, role: role}
	st.mu.Lock()
	s.traceHub.streams[key] = st
	s.traceHub.mu.Unlock()
	defer st.mu.Unlock()

	logPath := s.traceLogFilePath(projectID, taskID)
	_ = os.MkdirAll(filepath.Dir(logPath), 0o700)
	_ = os.Remove(logPath)
}

func appendTraceWindow(entries []TraceEntry, entry TraceEntry) []TraceEntry {
	if len(entries) == traceWindow {
		entries = entries[1:]
	}
	return append(entries, entry)
}

func (s *Store) AppendTaskTrace(projectID, taskID string, ev executor.ExecEvent) {
	if s == nil || taskID == "" {
		return
	}
	event := TraceEvent{
		Kind: ev.Kind, Timestamp: ev.Timestamp, ToolName: ev.ToolName,
		TurnNumber: ev.TurnNumber, InputTokens: ev.InputTokens, CachedTokens: ev.CachedTokens,
		OutputTokens: ev.OutputTokens, DurationMs: ev.DurationMs, IsError: ev.IsError,
	}
	if !event.normalize() {
		return
	}
	if ev.ExitCode != nil {
		event.ExitCode = new(*ev.ExitCode)
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	st := s.traceStream(projectID, taskID)
	if st == nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.active {
		return
	}
	st.seq++
	entry := TraceEntry{Seq: st.seq, TaskID: taskID, Engine: st.engine, Role: st.role, Event: event}
	st.events = appendTraceWindow(st.events, entry)
	st.notify()

	if raw, err := json.Marshal(entry); err == nil {
		logPath := s.traceLogFilePath(projectID, taskID)
		if f, openErr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); openErr == nil {
			_, _ = f.Write(append(raw, '\n'))
			_ = f.Close()
		}
	}
}

func (s *Store) EndTaskTrace(projectID, taskID string) {
	if s == nil || taskID == "" {
		return
	}
	key := traceStreamKey(projectID, taskID)
	s.traceHub.mu.Lock()
	defer s.traceHub.mu.Unlock()
	st := s.traceHub.streams[key]
	if st == nil {
		return
	}
	st.mu.Lock()
	st.active = false
	st.notify()
	delete(s.traceHub.streams, key)
	st.mu.Unlock()
}

// The rolling window is the queue. Closing the shared notification wakes all
// readers, including slow ones, without blocking the executor on any client.
func (st *activeTraceStream) notify() {
	if st.changed != nil {
		close(st.changed)
		st.changed = nil
	}
}

// Snapshot and subscribe in one critical section so a finishing task cannot
// lose its last batch between an initial snapshot and the first SSE update.
func (st *activeTraceStream) after(seq int) ([]TraceEntry, <-chan struct{}) {
	st.mu.Lock()
	defer st.mu.Unlock()
	count := min(len(st.events), max(0, st.seq-seq))
	out := make([]TraceEntry, count)
	copy(out, st.events[len(st.events)-count:])
	for i := range out {
		if code := out[i].Event.ExitCode; code != nil {
			out[i].Event.ExitCode = new(*code)
		}
	}
	if st.active && st.changed == nil {
		st.changed = make(chan struct{})
	}
	return out, st.changed
}

// ReadTaskTraceSnapshot retains the complete post-run history for internal
// callers. The interactive console only needs the most recent traceWindow.
func (s *Store) ReadTaskTraceSnapshot(projectID, taskID string) (bool, []TraceEntry) {
	if st := s.traceStream(projectID, taskID); st != nil {
		events, changed := st.after(0)
		if changed != nil {
			return true, events
		}
	}
	return false, s.traceHistory(context.Background(), projectID, taskID, false)
}

func (s *Store) traceHistory(ctx context.Context, projectID, taskID string, recent bool) []TraceEntry {
	out := []TraceEntry{}
	f, err := os.Open(s.traceLogFilePath(projectID, taskID))
	if err != nil {
		return out
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return out
	}
	size := info.Size()
	var start int64
	if recent {
		start = max(0, size-traceReplayBytes)
	}
	// Skip a partial first record and oversized legacy output lines. ReadLine
	// can resume at the next record where a Scanner would stop permanently.
	discard := start > 0
	if discard {
		start-- // a preceding newline preserves a record exactly at the boundary
	}
	reader := bufio.NewReaderSize(io.NewSectionReader(f, start, size-start), int(min(size-start+1, traceLineLimit)))
	for ctx.Err() == nil {
		line, more, err := reader.ReadLine()
		if err != nil {
			break
		}
		if discard || more {
			discard = more
			continue
		}
		var item TraceEntry
		if json.Unmarshal(line, &item) != nil || item.TaskID != taskID || item.Seq <= 0 || !item.Event.normalize() {
			continue
		}
		if len(out) > 0 && item.Seq <= out[len(out)-1].Seq {
			continue
		}
		item.Engine, item.Role = traceRoute(item.Engine, item.Role)
		if recent {
			out = appendTraceWindow(out, item)
		} else {
			out = append(out, item)
		}
	}
	return out
}
