package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alexpalyan/agent-office/internal/auth"
	"github.com/alexpalyan/agent-office/internal/config"
	"github.com/alexpalyan/agent-office/internal/state"
	"github.com/alexpalyan/agent-office/internal/statedb"
)

func TestProjectsAPIAndDeveloperScopeIsolation(t *testing.T) {
	home := t.TempDir()
	projDir := t.TempDir()
	tokens, err := auth.LoadOrInit(home)
	if err != nil {
		t.Fatal(err)
	}
	db, err := statedb.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	office := state.NewOffice(120, nil, nil, nil)
	if err := office.AttachStateDB(db); err != nil {
		t.Fatal(err)
	}
	srv := New(config.Runtime{HomeDir: home, Host: "127.0.0.1", Port: 3334}, nil, Options{
		Tokens: tokens, Office: office, StateDB: db,
	})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	doJSON := func(method, path string, payload any) (int, map[string]any) {
		t.Helper()
		var buf bytes.Buffer
		if payload != nil {
			_ = json.NewEncoder(&buf).Encode(payload)
		}
		req, err := http.NewRequest(method, ts.URL+path, &buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tokens.OfficeToken)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// Create project -> auto-creates default Team Lead with agy/gemini-4-neon-high.
	code, created := doJSON(http.MethodPost, "/projects", map[string]string{"cwd": projDir, "name": "Demo"})
	if code != http.StatusOK {
		t.Fatalf("POST /projects = %d %v", code, created)
	}
	proj := created["project"].(map[string]any)
	projID := proj["id"].(string)
	members := proj["members"].([]any)
	if len(members) != 1 || members[0].(map[string]any)["role"] != "team-lead" {
		t.Fatalf("expected default team-lead, got %v", members)
	}

	// Hire 1st developer with scope web/src.
	code, dev1Resp := doJSON(http.MethodPost, "/projects/"+projID+"/members", map[string]string{
		"role": "developer", "scope": "web/src",
	})
	if code != http.StatusOK {
		t.Fatalf("hire dev1 = %d %v", code, dev1Resp)
	}
	dev1ID := dev1Resp["member"].(map[string]any)["id"].(string)

	// Overlapping 2nd developer scope is rejected with 409.
	code, overlap := doJSON(http.MethodPost, "/projects/"+projID+"/members", map[string]string{
		"role": "developer", "scope": "web",
	})
	if code != http.StatusConflict || overlap["reason"] != "scope-overlap" {
		t.Fatalf("expected 409 scope-overlap, got %d %v", code, overlap)
	}

	// Disjoint 2nd developer scope succeeds.
	code, dev2Resp := doJSON(http.MethodPost, "/projects/"+projID+"/members", map[string]string{
		"role": "developer", "scope": "internal/state",
	})
	if code != http.StatusOK {
		t.Fatalf("hire dev2 = %d %v", code, dev2Resp)
	}
	dev2ID := dev2Resp["member"].(map[string]any)["id"].(string)

	// Hire marketer (no scope required).
	code, mktResp := doJSON(http.MethodPost, "/projects/"+projID+"/members", map[string]string{
		"role": "marketer",
	})
	if code != http.StatusOK {
		t.Fatalf("hire marketer = %d %v", code, mktResp)
	}

	// Dismiss dev1 & dev2 cleanly.
	for _, id := range []string{dev1ID, dev2ID} {
		code, resp := doJSON(http.MethodPost, "/projects/"+projID+"/members/"+id+"/dismiss", map[string]any{})
		if code != http.StatusOK || resp["resetOnly"] == true {
			t.Fatalf("dismiss %s = %d %v", id, code, resp)
		}
	}
	code, roster := doJSON(http.MethodGet, "/projects/"+projID+"/members", nil)
	if code != http.StatusOK || len(roster["members"].([]any)) != 2 {
		t.Fatalf("remaining members = %d %v, want 2 (team-lead + marketer)", code, roster)
	}

	// CreatedAt must be populated (non-zero).
	if dev1Resp["member"].(map[string]any)["createdAt"].(float64) == 0 {
		t.Fatalf("expected non-zero createdAt on hired member, got %v", dev1Resp["member"])
	}

	// Unknown role is rejected with 400 unknown-role.
	code, badRole := doJSON(http.MethodPost, "/projects/"+projID+"/members", map[string]string{
		"role": "wizard",
	})
	if code != http.StatusBadRequest || badRole["reason"] != "unknown-role" {
		t.Fatalf("expected 400 unknown-role, got %d %v", code, badRole)
	}

	// Unauthenticated GET /projects/{id}/tasks returns 401; GET /projects strips cwd & tasks.
	unauthTasks, err := http.Get(ts.URL + "/projects/" + projID + "/tasks")
	if err != nil {
		t.Fatal(err)
	}
	unauthTasks.Body.Close()
	if unauthTasks.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth GET tasks = %d, want 401", unauthTasks.StatusCode)
	}
	unauthProjs, err := http.Get(ts.URL + "/projects")
	if err != nil {
		t.Fatal(err)
	}
	defer unauthProjs.Body.Close()
	var up map[string]any
	_ = json.NewDecoder(unauthProjs.Body).Decode(&up)
	firstProj := up["projects"].([]any)[0].(map[string]any)
	if firstProj["cwd"] != nil && firstProj["cwd"] != "" {
		t.Fatalf("unauth GET /projects leaked cwd: %v", firstProj["cwd"])
	}
	if _, hasTasks := firstProj["tasks"]; hasTasks {
		t.Fatalf("unauth GET /projects leaked tasks: %v", firstProj["tasks"])
	}
	redacted := state.RedactForReadOnly(map[string]any{
		"type":     "projects_catalog",
		"projects": []map[string]any{{"id": projID, "cwd": projDir, "tasks": []any{"secret"}}},
	}).(map[string]any)
	rp := redacted["projects"].([]any)[0].(map[string]any)
	if _, ok := rp["cwd"]; ok {
		t.Fatalf("RedactForReadOnly kept cwd: %v", rp)
	}
	if _, ok := rp["tasks"]; ok {
		t.Fatalf("RedactForReadOnly kept tasks: %v", rp)
	}

	// Auto-attached external chat with empty scope must not block hiring a scoped developer.
	if err := db.CreateTeamMember(statedb.TeamMember{
		ID: "mem_chat_ext", ProjectID: projID, Name: "Chat Dev", Role: "developer",
		Agent: "agy", Model: "gemini-4-neon-high", SessionID: "antigravity:chat-1",
		AssignedScope: "", Status: "idle", HiredBy: "chat",
	}); err != nil {
		t.Fatal(err)
	}
	if err := office.ReloadProjects(); err != nil {
		t.Fatal(err)
	}
	code, afterChat := doJSON(http.MethodPost, "/projects/"+projID+"/members", map[string]string{
		"role": "developer", "scope": "cmd",
	})
	if code != http.StatusOK {
		t.Fatalf("hire scoped dev after external chat = %d %v", code, afterChat)
	}
}
