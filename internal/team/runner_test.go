package team

import (
	"reflect"
	"testing"
)

func TestBuildArgs(t *testing.T) {
	agyArgs, err := BuildArgs("agy", "gemini-4-neon-high", "team-lead", "antigravity:conv-1", "lead role", "do work")
	if err != nil {
		t.Fatal(err)
	}
	wantAgy := []string{"--model", "gemini-4-neon-high", "--conversation", "conv-1", "--prompt", "do work"}
	if !reflect.DeepEqual(agyArgs, wantAgy) {
		t.Fatalf("agy args = %#v, want %#v", agyArgs, wantAgy)
	}

	claudeArgs, err := BuildArgs("claude", "sonnet", "developer", "", "dev role", "fix bug")
	if err != nil {
		t.Fatal(err)
	}
	wantClaude := []string{"-p", "fix bug", "--output-format", "json", "--model", "sonnet", "--append-system-prompt", "dev role", "--permission-mode", "acceptEdits"}
	if !reflect.DeepEqual(claudeArgs, wantClaude) {
		t.Fatalf("claude args = %#v, want %#v", claudeArgs, wantClaude)
	}

	codexArgs, err := BuildArgs("codex", "default", "reviewer", "codex:t1", "rev role", "review diff")
	if err != nil {
		t.Fatal(err)
	}
	wantCodex := []string{"exec", "resume", "t1", "review diff"}
	if !reflect.DeepEqual(codexArgs, wantCodex) {
		t.Fatalf("codex args = %#v, want %#v", codexArgs, wantCodex)
	}
}

func TestParseClaudeJSONOutput(t *testing.T) {
	reply, sid := parseOutput("claude", `{"result":"All tests pass","session_id":"abc-123"}`)
	if reply != "All tests pass" || sid != "abc-123" {
		t.Fatalf("got (%q, %q)", reply, sid)
	}
}

func TestBuildArgsRejectsCrossAgentResume(t *testing.T) {
	claudeArgs, err := BuildArgs("claude", "sonnet", "team-lead", "antigravity:conv-1", "lead role", "hi")
	if err != nil {
		t.Fatal(err)
	}
	wantClaude := []string{"-p", "hi", "--output-format", "json", "--model", "sonnet", "--append-system-prompt", "lead role"}
	if !reflect.DeepEqual(claudeArgs, wantClaude) {
		t.Fatalf("claude should not resume antigravity session: got %#v, want %#v", claudeArgs, wantClaude)
	}

	codexArgs, err := BuildArgs("codex", "default", "developer", "antigravity:conv-1", "dev role", "hi")
	if err != nil {
		t.Fatal(err)
	}
	wantCodex := []string{"exec", "hi"}
	if !reflect.DeepEqual(codexArgs, wantCodex) {
		t.Fatalf("codex should not resume antigravity session: got %#v, want %#v", codexArgs, wantCodex)
	}

	claudeRaw, err := BuildArgs("claude", "sonnet", "developer", "abc-123", "dev role", "next")
	if err != nil {
		t.Fatal(err)
	}
	wantRaw := []string{"-p", "next", "--output-format", "json", "--model", "sonnet", "--resume", "abc-123", "--permission-mode", "acceptEdits"}
	if !reflect.DeepEqual(claudeRaw, wantRaw) {
		t.Fatalf("claude should resume raw session id: got %#v, want %#v", claudeRaw, wantRaw)
	}
}
