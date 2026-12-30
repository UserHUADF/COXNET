package workbench

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"research-agent/internal/executor"
)

func traceFixture(t *testing.T) (*Store, string, http.Handler) {
	t.Helper()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	p, _, err := store.createProject(t.Context(), createProjectInput{RequestID: "trace", Title: "Trace", TemplateID: "experiment"})
	if err != nil {
		t.Fatal(err)
	}
	return store, p.ProjectID, NewHandler(store, nil, HandlerConfig{})
}

func checkTracePayload(t *testing.T, raw string) {
	t.Helper()
	for _, forbidden := range []string{"private-marker", "thinking", "text_delta", `"sessionId"`, `"model"`, `"text"`, `"toolInput"`, `"toolOutput"`} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("unexpected trace field or content %q", forbidden)
		}
	}
}

func readTraceHTTP(t *testing.T, handler http.Handler, projectID string, active bool) []TraceEntry {
	t.Helper()
	url := projectsPath + "/" + projectID + "/tasks/task/trace"
	rec := doTestJSON(t, handler, http.MethodGet, url, nil)
	checkTracePayload(t, rec.Body.String())
	var snap struct {
		ProjectID string
		TaskID    string
		Active    bool
		Events    []TraceEntry
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &snap) != nil ||
		snap.ProjectID != projectID || snap.TaskID != "task" || snap.Active != active || snap.Events == nil {
		t.Fatalf("invalid trace snapshot: %d %s", rec.Code, rec.Body)
	}
	return snap.Events
}

func readTraceFrames(t *testing.T, rec *httptest.ResponseRecorder) []TraceEntry {
	t.Helper()
	raw := rec.Body.String()
	checkTracePayload(t, raw)
	const end = "event: done\ndata: {\"active\":false}\n\n"
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/event-stream" ||
		rec.Header().Get("Cache-Control") != "no-store" || !strings.HasSuffix(raw, end) {
		t.Fatalf("invalid stream: %d %v %q", rec.Code, rec.Header(), raw)
	}
	events := []TraceEntry{}
	for _, frame := range strings.Split(strings.TrimSuffix(raw, end), "\n\n") {
		if frame == "" {
			continue
		}
		entry, ok := strings.CutPrefix(frame, "event: trace\ndata: ")
		var item TraceEntry
		if !ok || json.Unmarshal([]byte(entry), &item) != nil {
			t.Fatalf("invalid frame: %q", frame)
		}
		events = append(events, item)
	}
	return events
}

func TestTaskTraceMinimizesBeforeSequencingAndWriting(t *testing.T) {
	store, projectID, handler := traceFixture(t)
	store.BeginTaskTrace(projectID, "task", "private-marker", "private-marker")
	if got := readTraceHTTP(t, handler, projectID, true); len(got) != 0 {
		t.Fatalf("unexpected initial events: %v", got)
	}
	const marker = "private-marker"
	code := 12
	emit := func(kind executor.EventKind, tool string) {
		store.AppendTaskTrace(projectID, "task", executor.ExecEvent{
			Kind: kind, SessionID: marker, Model: marker, Text: marker, ToolName: tool,
			ToolInput: marker, ToolOutput: marker, ExitCode: &code,
			TurnNumber: 7, InputTokens: 123, CachedTokens: 4, OutputTokens: 56, DurationMs: 720, IsError: true,
		})
	}
	emit(executor.EventThinking, marker)
	emit(executor.EventSessionInit, marker)
	store.BeginTaskTrace(projectID, "task", "codex-cli", "workflow_execute")
	emit(executor.EventTextDelta, marker)
	emit(executor.EventToolCall, "mcp__private-marker__lookup")
	emit(executor.EventToolResult, "Read")
	emit(executor.EventPeerCritic, "consult_peer_reviewer")
	emit(marker, "Read")
	emit(executor.EventGateRepair, "")
	emit(executor.EventUsageDone, "")
	code = 42
	active, snapshot := store.ReadTaskTraceSnapshot(projectID, "task")
	names := []string{"", "MCP", "Read", "consult_peer_reviewer", "", ""}
	if !active || len(snapshot) != len(names) {
		t.Fatalf("active=%t snapshot=%v", active, snapshot)
	}
	for i, item := range snapshot {
		ev := item.Event
		if item.Seq != i+1 || ev.ToolName != names[i] || ev.Timestamp.IsZero() ||
			ev.TurnNumber != 7 || ev.InputTokens != 123 || ev.CachedTokens != 4 || ev.OutputTokens != 56 ||
			ev.DurationMs != 720 || !ev.IsError || ev.ExitCode == nil || *ev.ExitCode != 12 {
			t.Fatalf("unexpected event: %+v", item)
		}
	}
	if snapshot[0].Engine != "" || snapshot[0].Role != "" || snapshot[1].Engine != "codex-cli" || snapshot[1].Role != "workflow_execute" {
		t.Fatalf("unexpected route: %+v", snapshot[:2])
	}
	*snapshot[0].Event.ExitCode = 23
	live := readTraceHTTP(t, handler, projectID, true)
	if *live[0].Event.ExitCode != 12 {
		t.Fatal("snapshot shares an exit code with the live buffer")
	}
	store.EndTaskTrace(projectID, "task")
	disk, err := os.ReadFile(store.traceLogFilePath(projectID, "task"))
	if err != nil {
		t.Fatal(err)
	}
	checkTracePayload(t, string(disk))
	if strings.Count(string(disk), "\n") != len(names) {
		t.Fatalf("unexpected number of persisted records: %s", disk)
	}
	if after := readTraceHTTP(t, handler, projectID, false); !reflect.DeepEqual(live, after) {
		t.Fatalf("live and persisted traces differ: %v vs %v", live, after)
	}
}

func TestTaskTraceLegacyReplay(t *testing.T) {
	store, projectID, handler := traceFixture(t)
	path := store.traceLogFilePath(projectID, "task")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const records = `{"taskId":"task","seq":1,"event":{"kind":"session_init","model":"private-marker","sessionId":"private-marker"}}
{"taskId":"task","seq":2,"event":{"kind":"thinking","text":"private-marker"}}
{"taskId":"task","seq":3,"engine":"private-marker","role":"private-marker","event":{"kind":"tool_call","toolName":"mcp__private-marker","toolInput":"private-marker"}}
{"taskId":"task","seq":4,"event":{"kind":"text_delta","text":"private-marker"}}
{"taskId":"other","seq":5,"event":{"kind":"tool_result","toolName":"Bash"}}
corrupt
{"taskId":"task","seq":3,"event":{"kind":"tool_result","toolName":"Bash"}}
{"taskId":"task","seq":6,"engine":"mock","role":"revision","event":{"kind":"tool_result","toolName":"private-marker","toolOutput":"private-marker","exitCode":0}}
`
	const final = `{"taskId":"task","seq":8,"event":{"kind":"usage_done","inputTokens":12}}`
	legacy := records + strings.Repeat("x", traceLineLimit+17) + "\n" + final
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	got := readTraceHTTP(t, handler, projectID, false)
	if len(got) != 4 || got[0].Seq != 1 || got[1].Seq != 3 || got[2].Seq != 6 || got[3].Seq != 8 ||
		got[1].Event.ToolName != "MCP" || got[1].Engine != "" || got[1].Role != "" ||
		got[2].Event.ToolName != "" || got[2].Role != "revision" || got[2].Engine != "mock" ||
		got[2].Event.ExitCode == nil || *got[2].Event.ExitCode != 0 || got[3].Event.InputTokens != 12 {
		t.Fatalf("unexpected legacy projection: %v", got)
	}
	rec := doTestJSON(t, handler, http.MethodGet, projectsPath+"/"+projectID+"/tasks/task/trace?stream=1", nil)
	if stream := readTraceFrames(t, rec); !reflect.DeepEqual(got, stream) {
		t.Fatalf("different SSE history: %v", stream)
	}
	if unchanged, err := os.ReadFile(path); err != nil || string(unchanged) != legacy {
		t.Fatal("legacy file modified on read", err)
	}
}

func TestTaskTraceHistoricalReadBoundaries(t *testing.T) {
	store, projectID, handler := traceFixture(t)
	path := store.traceLogFilePath(projectID, "task")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	const first = `{"taskId":"task","seq":1,"event":{"kind":"session_init"}}` + "\n"
	const last = `{"taskId":"task","seq":2,"event":{"kind":"usage_done"}}` + "\n"
	if _, err := f.WriteString(first); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("\n"+last), traceReplayBytes+64); err != nil {
		t.Fatal(err)
	}
	if got := readTraceHTTP(t, handler, projectID, false); len(got) != 1 || got[0].Seq != 2 {
		t.Fatalf("unexpected replay of oversized historical trace: %v", got)
	}
	if _, all := store.ReadTaskTraceSnapshot(projectID, "task"); len(all) != 2 || all[0].Seq != 1 || all[1].Seq != 2 {
		t.Fatalf("internal history should read all valid records: %v", all)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := store.traceHistory(ctx, projectID, "task", true); len(got) > 0 {
		t.Fatal("read continued after cancellation")
	}
}

// Hold the first flush long enough to fill the old 64-frame subscriber queue.
type blockingTraceRecorder struct {
	*httptest.ResponseRecorder
	ready  chan struct{}
	resume chan struct{}
}

func (w *blockingTraceRecorder) Flush() {
	if !w.Flushed {
		close(w.ready)
		<-w.resume
	}
	w.ResponseRecorder.Flush()
}

func TestTaskTraceSlowSubscribersReceiveFinalBatch(t *testing.T) {
	store, projectID, handler := traceFixture(t)
	store.BeginTaskTrace(projectID, "task", "mock", "revision")
	store.AppendTaskTrace(projectID, "task", executor.ExecEvent{Kind: executor.EventSessionInit})
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	resume := make(chan struct{})
	done := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		w := &blockingTraceRecorder{httptest.NewRecorder(), make(chan struct{}), resume}
		r := httptest.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1"+projectsPath+"/"+projectID+"/tasks/task/trace", nil)
		r.Header.Set("Accept", "text/event-stream")
		go func() {
			handler.ServeHTTP(w, r)
			done <- w.ResponseRecorder
		}()
		select {
		case <-w.ready:
		case <-ctx.Done():
			close(resume)
			t.Fatal("subscription did not flush")
		}
	}
	for i := 1; i <= 100; i++ {
		store.AppendTaskTrace(projectID, "task", executor.ExecEvent{Kind: executor.EventThinking, Text: "private-marker"})
		store.AppendTaskTrace(projectID, "task", executor.ExecEvent{Kind: executor.EventToolCall, TurnNumber: i, ToolInput: "private-marker"})
	}
	store.EndTaskTrace(projectID, "task")
	close(resume)
	for range 2 {
		select {
		case rec := <-done:
			stream := readTraceFrames(t, rec)
			if len(stream) != 101 {
				t.Fatalf("expected 101 events, got %d", len(stream))
			}
			for i, entry := range stream {
				if entry.Seq != i+1 || entry.Event.TurnNumber != i {
					t.Fatalf("event %d lost or duplicated: %+v", i+1, entry)
				}
			}
		case <-ctx.Done():
			t.Fatal("subscription did not finish")
		}
	}
}

func TestTaskTraceProbeAndDisconnectLeaveTaskActive(t *testing.T) {
	store, projectID, handler := traceFixture(t)
	store.BeginTaskTrace(projectID, "task", "mock", "revision")
	defer store.EndTaskTrace(projectID, "task")
	url := "http://127.0.0.1" + projectsPath + "/" + projectID + "/tasks/task/trace?stream=1"
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	probe := httptest.NewRecorder()
	handler.ServeHTTP(probe, httptest.NewRequestWithContext(ctx, http.MethodHead, url, nil))
	if ctx.Err() != nil || probe.Code != http.StatusOK || probe.Body.Len() != 0 || probe.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatal("HEAD waited for the task or returned a stream body")
	}
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	w := &blockingTraceRecorder{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		handler.ServeHTTP(w, httptest.NewRequestWithContext(streamCtx, http.MethodGet, url, nil))
	}()
	select {
	case <-w.ready:
	case <-ctx.Done():
		close(w.resume)
		t.Fatal("stream was never ready")
	}
	cancel()
	close(w.resume)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("stream did not release on disconnect")
	}
	store.AppendTaskTrace(projectID, "task", executor.ExecEvent{Kind: executor.EventSessionInit})
	if got := readTraceHTTP(t, handler, projectID, true); len(got) != 1 || got[0].Seq != 1 {
		t.Fatal("client disconnect disrupted the active task")
	}
}
