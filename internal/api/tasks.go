package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/tasks"
)

type runTaskRequest struct {
	Kind string `json:"kind"`
}

func (s *Server) taskRuns(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "task history requires the SQLite store")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	runs, err := s.store.ListTaskRuns(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

func (s *Server) runTask(w http.ResponseWriter, r *http.Request) {
	var req runTaskRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Kind == "" {
		req.Kind = tasks.SnapshotKind
	}
	var run model.TaskRun
	var err error
	switch req.Kind {
	case tasks.SnapshotKind:
		if s.taskRunner == nil {
			writeError(w, http.StatusServiceUnavailable, "task runner is not configured")
			return
		}
		run, err = s.taskRunner.RunSnapshot(r.Context(), "manual")
	case tasks.ReportKind:
		run, err = s.RunReport(r.Context(), "manual")
	default:
		writeError(w, http.StatusBadRequest, "unsupported task kind")
		return
	}
	if errors.Is(err, tasks.ErrBusy) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}
