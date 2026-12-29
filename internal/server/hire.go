package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/alexpalyan/agent-office/internal/hire"
	"github.com/alexpalyan/agent-office/internal/state"
)

func (s *Server) handleGetHireOptions(w http.ResponseWriter, r *http.Request, _ []byte) {
	var opts hire.Options
	if s.hire != nil {
		opts = s.hire.Options()
	} else {
		opts = hire.Options{
			DefaultAgent: state.DefaultTeamAgent,
			DefaultModel: state.DefaultTeamModel,
			Roles:        hire.BuiltInRoles(),
			Reason:       "hire-unavailable",
		}
	}
	projectID := r.URL.Query().Get("projectId")
	resp := map[string]any{
		"available":        opts.Available,
		"modelsRefreshing": opts.ModelsRefreshing,
		"reason":           opts.Reason,
		"defaultAgent":     opts.DefaultAgent,
		"defaultModel":     opts.DefaultModel,
		"agents":           opts.Agents,
		"roles":            opts.Roles,
	}
	if projectID != "" && s.office != nil {
		if proj, ok := s.office.GetProject(projectID); ok {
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
			resp["projectId"] = proj.ID
			resp["projectName"] = proj.Name
			resp["cwd"] = proj.CWD
			resp["defaultAgent"] = proj.DefaultAgent
			resp["defaultModel"] = proj.DefaultModel
			resp["occupiedDeveloperScopes"] = occupied
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handlePostHire(w http.ResponseWriter, _ *http.Request, body []byte) {
	var req struct {
		ProjectID string `json:"projectId"`
		Role      string `json:"role"`
		Name      string `json:"name"`
		Agent     string `json:"agent"`
		Model     string `json:"model"`
		Scope     string `json:"scope"`
		Task      string `json:"task"`
	}
	if !decodeStrictJSON(body, &req) || req.ProjectID == "" || req.Role == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": "bad-request"})
		return
	}
	forward, _ := json.Marshal(map[string]any{
		"role":    req.Role,
		"name":    req.Name,
		"agent":   req.Agent,
		"model":   req.Model,
		"scope":   req.Scope,
		"task":    req.Task,
		"hiredBy": "user",
	})
	s.hireProjectMember(w, req.ProjectID, forward)
}

func (s *Server) handlePostHireDismiss(w http.ResponseWriter, _ *http.Request, body []byte) {
	var req struct {
		ProjectID string `json:"projectId"`
		MemberID  string `json:"memberId"`
		SessionID string `json:"sessionId"`
	}
	if !decodeStrictJSON(body, &req) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"reason": "bad-request"})
		return
	}
	projectID, memberID := req.ProjectID, req.MemberID
	if (projectID == "" || memberID == "") && req.SessionID != "" {
		for _, proj := range s.office.ProjectsSnapshot() {
			for _, m := range proj.Members {
				if m.SessionID == req.SessionID {
					projectID, memberID = proj.ID, m.ID
					break
				}
			}
		}
	}
	if projectID == "" || memberID == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"reason": "unknown-member"})
		return
	}
	if s.team != nil {
		s.team.Cancel(memberID)
	}
	_, resetOnly, err := s.office.DismissMember(projectID, memberID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"reason": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "resetOnly": resetOnly})
}

func decodeStrictJSON(data []byte, destination any) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return false
	}
	return true
}
