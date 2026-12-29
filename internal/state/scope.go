package state

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

var (
	ErrInvalidScope = errors.New("invalid-scope")
	ErrScopeOverlap = errors.New("scope-overlap")
	ErrScopeNeeded  = errors.New("scope-required-for-multiple-developers")
)

// NormalizeScope validates and normalizes a developer folder scope relative to
// projectCWD. Empty or "." denotes the whole project root.
func NormalizeScope(projectCWD, raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "." || s == "./" {
		return "", nil
	}
	if strings.ContainsRune(s, '\x00') || strings.ContainsAny(s, "\r\n") {
		return "", fmt.Errorf("%w: invalid characters", ErrInvalidScope)
	}
	if filepath.IsAbs(s) {
		if projectCWD == "" {
			return "", fmt.Errorf("%w: must be relative to project root", ErrInvalidScope)
		}
		absRoot, err := filepath.Abs(projectCWD)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(absRoot, filepath.Clean(s))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("%w: %q is outside project root", ErrInvalidScope, s)
		}
		s = rel
	}
	cleaned := filepath.ToSlash(filepath.Clean(s))
	if cleaned == "." || cleaned == "" {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("%w: %q escapes project root", ErrInvalidScope, raw)
	}
	return strings.Trim(cleaned, "/"), nil
}

// ScopesOverlap reports whether two normalized relative scopes touch any common
// directory (empty scope represents the entire project root and overlaps everything).
func ScopesOverlap(a, b string) bool {
	na := strings.Trim(strings.TrimSpace(filepath.ToSlash(a)), "/")
	nb := strings.Trim(strings.TrimSpace(filepath.ToSlash(b)), "/")
	if na == "" || na == "." || nb == "" || nb == "." {
		return true
	}
	if na == nb {
		return true
	}
	return strings.HasPrefix(nb, na+"/") || strings.HasPrefix(na, nb+"/")
}

// ValidateDeveloperScope ensures multiple active developers inside one project
// work in non-overlapping subdirectories.
func ValidateDeveloperScope(existing []TeamMemberInfo, targetMemberID, proposedScope string) error {
	var others []TeamMemberInfo
	for _, m := range existing {
		if m.Role != "developer" || m.ID == targetMemberID {
			continue
		}
		// Auto-attached external chats (hiredBy=chat with no explicit scope)
		// must not block hiring explicit developers into subdirectories.
		if m.HiredBy == "chat" && m.AssignedScope == "" {
			continue
		}
		others = append(others, m)
	}
	if len(others) == 0 {
		return nil
	}
	if proposedScope == "" {
		return fmt.Errorf("%w: assign a dedicated subdirectory (--scope) when multiple developers work in the same project", ErrScopeNeeded)
	}
	for _, other := range others {
		if ScopesOverlap(other.AssignedScope, proposedScope) {
			label := other.AssignedScope
			if label == "" {
				label = "<project root>"
			}
			return fmt.Errorf("%w: %q overlaps with developer %s (%s)", ErrScopeOverlap, proposedScope, other.Name, label)
		}
	}
	return nil
}
