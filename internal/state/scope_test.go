package state

import (
	"errors"
	"testing"
)

func TestNormalizeScope(t *testing.T) {
	root := "/tmp/my-project"
	cases := []struct {
		raw  string
		want string
		err  bool
	}{
		{"", "", false},
		{".", "", false},
		{"web/src", "web/src", false},
		{"./internal/state/", "internal/state", false},
		{"/tmp/my-project/web/src", "web/src", false},
		{"../other", "", true},
		{"/etc/passwd", "", true},
	}
	for _, tc := range cases {
		got, err := NormalizeScope(root, tc.raw)
		if tc.err && err == nil {
			t.Errorf("NormalizeScope(%q) succeeded (%q), want error", tc.raw, got)
		}
		if !tc.err && (err != nil || got != tc.want) {
			t.Errorf("NormalizeScope(%q) = (%q, %v), want (%q, nil)", tc.raw, got, err, tc.want)
		}
	}
}

func TestValidateDeveloperScopeIsolation(t *testing.T) {
	// First developer can have empty scope.
	if err := ValidateDeveloperScope(nil, "d1", ""); err != nil {
		t.Fatalf("first dev empty scope failed: %v", err)
	}

	existing := []TeamMemberInfo{{ID: "d1", Name: "Dev 1", Role: "developer", AssignedScope: "web/src"}}
	// Second developer without scope is rejected.
	if err := ValidateDeveloperScope(existing, "d2", ""); !errors.Is(err, ErrScopeNeeded) {
		t.Fatalf("expected ErrScopeNeeded, got %v", err)
	}
	// Overlapping parent or child scope is rejected.
	for _, bad := range []string{"web", "web/src", "web/src/components"} {
		if err := ValidateDeveloperScope(existing, "d2", bad); !errors.Is(err, ErrScopeOverlap) {
			t.Fatalf("scope %q expected ErrScopeOverlap, got %v", bad, err)
		}
	}
	// Disjoint scope is accepted.
	if err := ValidateDeveloperScope(existing, "d2", "internal/state"); err != nil {
		t.Fatalf("disjoint scope rejected: %v", err)
	}
	// Updating same developer's own scope is accepted.
	if err := ValidateDeveloperScope(existing, "d1", "web/src/components"); err != nil {
		t.Fatalf("updating own scope rejected: %v", err)
	}
	// Non-developer roles don't block developer scopes.
	withOther := []TeamMemberInfo{{ID: "m1", Name: "Marketer", Role: "marketer", AssignedScope: ""}}
	if err := ValidateDeveloperScope(withOther, "d1", ""); err != nil {
		t.Fatalf("non-developer blocked dev scope: %v", err)
	}
}
