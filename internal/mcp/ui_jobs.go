package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	uiJobMaxConcurrent = 4
	uiJobMaxHistory    = 30
	uiJobMaxLogs       = 400
)

type uiJobLogEntry struct {
	Timestamp string `json:"timestamp"`
	Message   string `json:"message"`
}

type uiJobSnapshot struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind"`
	ProjectDir  string          `json:"project_dir,omitempty"`
	State       string          `json:"state"`
	Stage       string          `json:"stage,omitempty"`
	StartedAt   string          `json:"started_at"`
	FinishedAt  string          `json:"finished_at,omitempty"`
	DurationMS  int64           `json:"duration_ms"`
	Error       string          `json:"error,omitempty"`
	Receipt     *uiGateReceipt  `json:"receipt,omitempty"`
	Logs        []uiJobLogEntry `json:"logs,omitempty"`
	DroppedLogs int             `json:"dropped_logs,omitempty"`
}

type uiJobRecord struct {
	id          string
	kind        string
	projectDir  string
	state       string
	stage       string
	startedAt   time.Time
	finishedAt  time.Time
	errMsg      string
	receipt     *uiGateReceipt
	logs        []uiJobLogEntry
	droppedLogs int
	cancel      context.CancelFunc
}

type uiJobManager struct {
	mu      sync.Mutex
	jobs    map[string]*uiJobRecord
	order   []string
	running int
}

func newUIJobManager() *uiJobManager {
	return &uiJobManager{jobs: make(map[string]*uiJobRecord)}
}

func randomUIJobID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "job_" + hex.EncodeToString(b[:])
}

func (m *uiJobManager) appendLog(rec *uiJobRecord, msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(rec.logs) >= uiJobMaxLogs {
		rec.logs = rec.logs[1:]
		rec.droppedLogs++
	}
	rec.logs = append(rec.logs, uiJobLogEntry{
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Message:   msg,
	})
}

func (m *uiJobManager) setStage(rec *uiJobRecord, stage string) {
	m.mu.Lock()
	rec.stage = stage
	m.mu.Unlock()
}

func (m *uiJobManager) pruneLocked() {
	if len(m.order) <= uiJobMaxHistory {
		return
	}
	kept := make([]string, 0, len(m.order))
	for _, id := range m.order {
		rec := m.jobs[id]
		if rec == nil {
			continue
		}
		if rec.state == "running" || len(kept) < uiJobMaxHistory {
			kept = append(kept, id)
		} else {
			delete(m.jobs, id)
		}
	}
	m.order = kept
}

func (m *uiJobManager) Start(kind, projectDir string, fn func(ctx context.Context, logf func(string, ...any), setStage func(string)) (*uiGateReceipt, error)) (string, error) {
	m.mu.Lock()
	if m.running >= uiJobMaxConcurrent {
		m.mu.Unlock()
		return "", errors.New("maximum concurrent gate jobs reached (4); cancel or wait for one to finish")
	}
	id := randomUIJobID()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	rec := &uiJobRecord{
		id:         id,
		kind:       kind,
		projectDir: projectDir,
		state:      "running",
		stage:      "starting",
		startedAt:  time.Now().UTC(),
		cancel:     cancel,
	}
	m.jobs[id] = rec
	m.order = append([]string{id}, m.order...)
	m.running++
	m.pruneLocked()
	m.mu.Unlock()

	logf := func(format string, args ...any) {
		m.appendLog(rec, fmt.Sprintf(format, args...))
	}
	setStage := func(st string) {
		m.setStage(rec, st)
	}

	go func() {
		var (
			receipt  *uiGateReceipt
			err      error
			panicVal any
		)
		defer func() {
			ctxErr := ctx.Err()
			cancel()
			m.mu.Lock()
			defer m.mu.Unlock()
			rec.finishedAt = time.Now().UTC()
			rec.receipt = receipt
			switch {
			case panicVal != nil:
				rec.state = "failed"
				rec.stage = "failed"
				rec.errMsg = fmt.Sprintf("internal panic: %v", panicVal)
			case errors.Is(ctxErr, context.Canceled):
				rec.state = "cancelled"
				rec.stage = "cancelled"
				rec.errMsg = "cancelled by user"
			case errors.Is(ctxErr, context.DeadlineExceeded):
				rec.state = "failed"
				rec.stage = "timed_out"
				rec.errMsg = "gate job timed out"
			case err != nil:
				rec.state = "failed"
				rec.stage = "failed"
				rec.errMsg = err.Error()
			default:
				rec.state = "succeeded"
				rec.stage = "done"
			}
			if m.running > 0 {
				m.running--
			}
			m.pruneLocked()
		}()
		func() {
			defer func() {
				if r := recover(); r != nil {
					panicVal = r
				}
			}()
			receipt, err = fn(ctx, logf, setStage)
		}()
	}()

	return id, nil
}

func (m *uiJobManager) snapshotLocked(rec *uiJobRecord, includeLogs bool) uiJobSnapshot {
	end := rec.finishedAt
	if end.IsZero() {
		end = time.Now().UTC()
	}
	snap := uiJobSnapshot{
		ID:          rec.id,
		Kind:        rec.kind,
		ProjectDir:  rec.projectDir,
		State:       rec.state,
		Stage:       rec.stage,
		StartedAt:   rec.startedAt.Format(time.RFC3339),
		DurationMS:  end.Sub(rec.startedAt).Milliseconds(),
		Error:       rec.errMsg,
		Receipt:     rec.receipt,
		DroppedLogs: rec.droppedLogs,
	}
	if !rec.finishedAt.IsZero() {
		snap.FinishedAt = rec.finishedAt.Format(time.RFC3339)
	}
	if includeLogs && len(rec.logs) > 0 {
		snap.Logs = append([]uiJobLogEntry(nil), rec.logs...)
	}
	return snap
}

func (m *uiJobManager) Status(id string) (uiJobSnapshot, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.jobs[id]
	if !ok {
		return uiJobSnapshot{}, false
	}
	return m.snapshotLocked(rec, true), true
}

func (m *uiJobManager) List() []uiJobSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]uiJobSnapshot, 0, len(m.order))
	for _, id := range m.order {
		if rec, ok := m.jobs[id]; ok && rec != nil {
			out = append(out, m.snapshotLocked(rec, false))
		}
	}
	return out
}

func (m *uiJobManager) Cancel(id string) (uiJobSnapshot, bool) {
	m.mu.Lock()
	rec, ok := m.jobs[id]
	if !ok {
		m.mu.Unlock()
		return uiJobSnapshot{}, false
	}
	if rec.state != "running" {
		snap := m.snapshotLocked(rec, true)
		m.mu.Unlock()
		return snap, true
	}
	cancel := rec.cancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.appendLog(rec, "Cancellation requested by user.")
	return m.Status(id)
}

func (s *Server) jobManager() *uiJobManager {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.uiJobs == nil {
		s.uiJobs = newUIJobManager()
	}
	return s.uiJobs
}

func (s *Server) uiJobToolDefinitions() []Tool {
	return []Tool{
		{
			Name:        "ui_start_gate_job",
			Title:       "UI Start Async Gate Job",
			Description: "App-only: launch a cancellable background Sila gate run with live log streaming.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"project_dir": {Type: "string", Description: "Repository directory path"},
					"mode":        {Type: "string", Description: "Gate mode: pre-commit, scoped, scar-tissue, or report-card"},
				},
			},
			Meta: appOnlyMeta(),
		},
		{
			Name:        "ui_gate_job_status",
			Title:       "UI Gate Job Status",
			Description: "App-only: poll live logs/receipt for an async gate job, cancel it, or list recent jobs.",
			Category:    ToolCategoryRead,
			InputSchema: InputSchema{
				Type: "object",
				Properties: map[string]PropertySchema{
					"job_id": {Type: "string", Description: "Optional job ID to inspect or cancel"},
					"action": {Type: "string", Description: "Optional action: status (default) or cancel"},
				},
			},
			Meta: appOnlyMeta(),
		},
	}
}

func (s *Server) handleUIStartGateJob(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		ProjectDir string `json:"project_dir"`
		Mode       string `json:"mode"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	mode, err := validateUIGateMode(args.Mode, true)
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	projectID, repoDir := s.resolveUIMemoryProject(args.ProjectDir)
	if repoDir == "" {
		s.sendUIToolError(req.ID, map[string]any{"error": "project directory not found"}, "project directory not found")
		return
	}

	jobID, err := s.jobManager().Start("gate:"+mode, repoDir, func(ctx context.Context, logf func(string, ...any), setStage func(string)) (*uiGateReceipt, error) {
		setStage("running " + mode)
		logf("Starting Sila %s gate on %s", mode, repoDir)
		receipt := s.runUIGateMode(ctx, projectID, repoDir, mode)
		if ctx.Err() != nil {
			return receipt, ctx.Err()
		}
		for _, chk := range receipt.Checks {
			logf("[%s] %s (%dms): %s", strings.ToUpper(chk.Status), chk.Name, chk.DurationMS, chk.Detail)
		}
		if receipt.Clean {
			logf("Gate %s passed cleanly (%d checks).", mode, len(receipt.Checks))
		} else {
			logf("Gate %s reported failures (%d checks).", mode, len(receipt.Checks))
		}
		return receipt, nil
	})
	if err != nil {
		s.sendUIToolError(req.ID, map[string]any{"error": err.Error()}, err.Error())
		return
	}
	snap, _ := s.jobManager().Status(jobID)
	s.sendUIToolResult(req.ID, map[string]any{
		"job_id": jobID,
		"job":    snap,
	}, fmt.Sprintf("Started async %s gate job %s.", mode, jobID))
}

func (s *Server) handleUIGateJobStatus(req JSONRPCRequest, rawArgs json.RawMessage) {
	var args struct {
		JobID  string `json:"job_id"`
		Action string `json:"action"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			s.sendError(req.ID, -32602, "Invalid params", err.Error())
			return
		}
	}
	jobID := strings.TrimSpace(args.JobID)
	if jobID == "" {
		jobs := s.jobManager().List()
		s.sendUIToolResult(req.ID, map[string]any{"jobs": jobs}, fmt.Sprintf("%d gate job(s).", len(jobs)))
		return
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	var (
		snap uiJobSnapshot
		ok   bool
	)
	if action == "cancel" {
		snap, ok = s.jobManager().Cancel(jobID)
	} else {
		snap, ok = s.jobManager().Status(jobID)
	}
	if !ok {
		s.sendUIToolError(req.ID, map[string]any{"error": "job not found: " + jobID}, "job not found: "+jobID)
		return
	}
	s.sendUIToolResult(req.ID, map[string]any{"job": snap}, fmt.Sprintf("Job %s: %s (%s)", snap.ID, snap.State, snap.Stage))
}
