package workbench

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

func (s *Store) handleGetTaskTrace(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.PathValue("id"))
	taskID := strings.TrimSpace(r.PathValue("taskId"))
	if _, err := s.getProject(r.Context(), projectID); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "项目不存在。")
		return
	} else if err != nil {
		writeStoreError(w, "load project for trace", err)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	wantsSSE := strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/event-stream") ||
		r.URL.Query().Get("stream") == "1"
	// A Go GET route also accepts HEAD. A probe should never wait for a task.
	if r.Method == http.MethodHead {
		if wantsSSE {
			w.Header().Set("Content-Type", "text/event-stream")
		} else {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(http.StatusOK)
		return
	}

	st := s.traceStream(projectID, taskID)
	var items []TraceEntry
	var changed <-chan struct{}
	if st != nil {
		items, changed = st.after(0)
	} else {
		items = s.traceHistory(r.Context(), projectID, taskID, true)
	}

	if !wantsSSE {
		writeJSON(w, http.StatusOK, struct {
			ProjectID string       `json:"projectId"`
			TaskID    string       `json:"taskId"`
			Active    bool         `json:"active"`
			Events    []TraceEntry `json:"events"`
		}{
			ProjectID: projectID,
			TaskID:    taskID,
			Active:    changed != nil,
			Events:    items,
		})
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "STREAM_UNSUPPORTED", "当前连接不支持 SSE 推流。")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)

	lastSeq := 0
	for {
		for _, item := range items {
			if r.Context().Err() != nil {
				return
			}
			raw, err := json.Marshal(item)
			if err != nil {
				return
			}
			if _, err := fmt.Fprintf(w, "event: trace\ndata: %s\n\n", raw); err != nil {
				return
			}
			lastSeq = item.Seq
		}
		if changed == nil {
			_, _ = fmt.Fprint(w, "event: done\ndata: {\"active\":false}\n\n")
			flusher.Flush()
			return
		}
		flusher.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-changed:
			items, changed = st.after(lastSeq)
		}
	}
}
