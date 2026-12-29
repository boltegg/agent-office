package server

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/alexpalyan/agent-office/internal/hire"
	"github.com/alexpalyan/agent-office/internal/state"
	"github.com/alexpalyan/agent-office/internal/statedb"
)

// requireOwnerOrUI accepts either the browser UI token or the office owner bearer/HMAC token
// (used by `agent-office team ...` and `agent-office project ...` CLI commands).
func (s *Server) requireOwnerOrUI(limit int64, next func(http.ResponseWriter, *http.Request, []byte)) http.HandlerFunc {
	return s.readBody(limit, func(w http.ResponseWriter, r *http.Request, body []byte) {
		ar := s.authenticate(r, body)
		if ar.kind != authUI && ar.kind != authOffice {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return
		}
		next(w, r, body)
	})
}

func (s *Server) isTrustedRead(r *http.Request) bool {
	ar := s.authenticate(r, nil)
	return ar.kind == authUI || ar.kind == authOffice
}

func (s *Server) handleGetProjects(w http.ResponseWriter, r *http.Request) {
	projects := s.office.ProjectsSnapshot()
	if !s.isTrustedRead(r) {
		for i := range projects {
			projects[i].CWD = ""
			projects[i].Tasks = nil
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"projects": projects,
	})
}

func (s *Server) handlePostProjects(w http.ResponseWriter, _ *http.Request, body []byte) {
	var req struct {
		Name         string `json:"name"`
		CWD          string `json:"cwd"`
		DefaultAgent string `json:"defaultAgent"`
		DefaultModel string `json:"defaultModel"`
	}
	if !decodeStrictJSON(body, &req) || strings.TrimSpace(req.CWD) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": "bad-request", "error": "cwd is required"})
		return
	}
	resolved, err := hire.ValidateWorkingDirectory(req.CWD, "")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": err.Error(), "error": err.Error()})
		return
	}
	proj, created, err := s.office.EnsureProject(resolved, strings.TrimSpace(req.Name), strings.TrimSpace(req.DefaultAgent), strings.TrimSpace(req.DefaultModel))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"reason": "project-create-failed", "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"project": proj,
		"created": created,
	})
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request, _ []byte) {
	id := r.PathValue("id")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": "bad-request"})
		return
	}
	if s.team != nil {
		s.team.CancelProject(id)
	}
	if err := s.office.ArchiveProject(id); err != nil {
		if errors.Is(err, statedb.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"reason": "project-not-found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"reason": "archive-failed", "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetProjectMembers(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	proj, ok := s.office.GetProject(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"reason": "project-not-found"})
		return
	}
	var occupied []string
	for _, m := range proj.Members {
		if m.Role == "developer" {
			if m.HiredBy == "chat" && m.AssignedScope == "" {
				continue
			}
			if m.AssignedScope == "" {
				occupied = append(occupied, "<project root>")
			} else {
				occupied = append(occupied, m.AssignedScope)
			}
		}
	}
	cwd := proj.CWD
	if !s.isTrustedRead(r) {
		cwd = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"projectId":               proj.ID,
		"projectName":             proj.Name,
		"cwd":                     cwd,
		"members":                 proj.Members,
		"occupiedDeveloperScopes": occupied,
	})
}

func (s *Server) handlePostProjectMembers(w http.ResponseWriter, r *http.Request, body []byte) {
	id := r.PathValue("id")
	s.hireProjectMember(w, id, body)
}

func (s *Server) hireProjectMember(w http.ResponseWriter, projectID string, body []byte) {
	var req struct {
		Role    string `json:"role"`
		Name    string `json:"name"`
		Agent   string `json:"agent"`
		Model   string `json:"model"`
		Scope   string `json:"scope"`
		Task    string `json:"task"`
		HiredBy string `json:"hiredBy"`
	}
	if !decodeStrictJSON(body, &req) || strings.TrimSpace(req.Role) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": "bad-request", "error": "role is required"})
		return
	}
	proj, ok := s.office.GetProject(projectID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"reason": "project-not-found", "error": "project not found"})
		return
	}
	member, err := s.office.HireMember(projectID, req.Role, req.Name, req.Agent, req.Model, req.Scope, req.HiredBy)
	if err != nil {
		writeScopeOrHireError(w, err)
		return
	}
	resp := map[string]any{"member": member}
	if strings.TrimSpace(req.Task) != "" {
		task, err := s.office.CreateProjectTask(projectID, member.ID, "", req.Task, member.AssignedScope, firstNonEmpty(req.HiredBy, "user"))
		if err != nil {
			writeScopeOrHireError(w, err)
			return
		}
		if s.team != nil {
			if err := s.team.StartTask(proj, member, task); err != nil {
				_ = s.office.UpdateProjectTask(task.ID, "failed", err.Error())
				task.Status = "failed"
				task.Result = err.Error()
			}
		}
		resp["task"] = task
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handlePostDismissMember(w http.ResponseWriter, r *http.Request, _ []byte) {
	projectID := r.PathValue("id")
	memberID := r.PathValue("memberId")
	if projectID == "" || memberID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": "bad-request"})
		return
	}
	if s.team != nil {
		s.team.Cancel(memberID)
	}
	_, resetOnly, err := s.office.DismissMember(projectID, memberID)
	if err != nil {
		if errors.Is(err, statedb.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"reason": "member-not-found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"reason": "dismiss-failed", "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "resetOnly": resetOnly})
}

func (s *Server) handleGetProjectTasks(w http.ResponseWriter, r *http.Request) {
	if !s.isTrustedRead(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
		return
	}
	projectID := r.PathValue("id")
	proj, ok := s.office.GetProject(projectID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"reason": "project-not-found"})
		return
	}
	taskID := r.URL.Query().Get("taskId")
	if taskID != "" {
		for _, t := range proj.Tasks {
			if t.ID == taskID {
				writeJSON(w, http.StatusOK, map[string]any{"task": t})
				return
			}
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"reason": "task-not-found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"projectId": proj.ID,
		"tasks":     proj.Tasks,
	})
}

func (s *Server) handlePostProjectTasks(w http.ResponseWriter, r *http.Request, body []byte) {
	projectID := r.PathValue("id")
	proj, ok := s.office.GetProject(projectID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"reason": "project-not-found", "error": "project not found"})
		return
	}
	var req struct {
		To          string `json:"to"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Task        string `json:"task"`
		Scope       string `json:"scope"`
		CreatedBy   string `json:"createdBy"`
	}
	if !decodeStrictJSON(body, &req) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": "bad-request", "error": "invalid JSON"})
		return
	}
	text := strings.TrimSpace(req.Description)
	if text == "" {
		text = strings.TrimSpace(req.Task)
	}
	if text == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": "bad-request", "error": "task text is required"})
		return
	}
	member, found := s.office.ResolveMemberForProject(projectID, req.To)
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]string{"reason": "member-not-found", "error": "target member or role not found in project"})
		return
	}
	scope := req.Scope
	if scope == "" && member.AssignedScope != "" {
		scope = member.AssignedScope
	}
	task, err := s.office.CreateProjectTask(projectID, member.ID, req.Title, text, scope, firstNonEmpty(req.CreatedBy, "user"))
	if err != nil {
		writeScopeOrHireError(w, err)
		return
	}
	if s.team != nil {
		if err := s.team.StartTask(proj, member, task); err != nil {
			_ = s.office.UpdateProjectTask(task.ID, "failed", err.Error())
			task.Status = "failed"
			task.Result = err.Error()
			writeJSON(w, http.StatusConflict, map[string]any{"reason": "member-busy", "error": err.Error(), "task": task})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task, "member": member})
}

func writeScopeOrHireError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, statedb.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"reason": "not-found", "error": err.Error()})
	case errors.Is(err, state.ErrUnknownRole):
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": "unknown-role", "error": err.Error()})
	case errors.Is(err, state.ErrInvalidScope):
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": "invalid-scope", "error": err.Error()})
	case errors.Is(err, state.ErrScopeNeeded):
		writeJSON(w, http.StatusConflict, map[string]string{"reason": "scope-required", "error": err.Error()})
	case errors.Is(err, state.ErrScopeOverlap):
		writeJSON(w, http.StatusConflict, map[string]string{"reason": "scope-overlap", "error": err.Error()})
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": "hire-failed", "error": err.Error()})
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Keep unused context import check clean when referenced in tests.
var _ = context.Background
