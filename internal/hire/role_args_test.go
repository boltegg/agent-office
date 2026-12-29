package hire

import "testing"

func TestValidateRoleArgs(t *testing.T) {
	if err := validateRoleArgs("claude", []string{"--permission-mode", "acceptEdits"}); err != nil {
		t.Fatalf("valid claude args rejected: %v", err)
	}
	if err := validateRoleArgs("gemini", []string{"--approval-mode", "auto_edit"}); err != nil {
		t.Fatalf("valid gemini args rejected: %v", err)
	}
	if err := validateRoleArgs("codex", []string{"--sandbox", "workspace-write"}); err != nil {
		t.Fatalf("valid codex args rejected: %v", err)
	}
	if err := validateRoleArgs("claude", []string{"--permission-mode", "bypassPermissions"}); err == nil {
		t.Fatal("disallowed claude permission mode accepted")
	}
	if err := validateRoleArgs("claude", []string{"--model", "x"}); err == nil {
		t.Fatal("unexpected flag accepted")
	}
}
