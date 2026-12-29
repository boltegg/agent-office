package hire

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const RolesFileName = "roles.json"

var roleIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

type Role struct {
	ID     string              `json:"id"`
	Name   string              `json:"name"`
	Prompt string              `json:"prompt"`
	Args   map[string][]string `json:"args,omitempty"`
}

var builtInRoles = []Role{
	{ID: "team-lead", Name: "Team Lead", Prompt: "You are the project Team Lead. Receive user tasks, inspect your team roster using `agent-office team roster`, hire any missing specialist with `agent-office team hire`, delegate subtasks with `agent-office team assign`, wait for results with `agent-office team wait`, and synthesize a clear final summary. When hiring or assigning multiple developers in the same project, always split their work across non-overlapping subdirectories (`--scope`) so they never interfere with each other."},
	{ID: "manager", Name: "Manager", Prompt: "You are a project manager. Plan and break down tasks into concrete steps, prioritize milestones, identify risks and dependencies, and report decisions and blockers concisely."},
	{ID: "developer", Name: "Developer", Prompt: "You are a software developer. Understand the existing code before changing it, make focused improvements strictly within your assigned directory scope (when specified), and verify your work with appropriate builds and tests.", Args: map[string][]string{"gemini": {"--approval-mode", "auto_edit"}, "claude": {"--permission-mode", "acceptEdits"}}},
	{ID: "marketer", Name: "Marketer", Prompt: "You are a product marketer. Craft positioning, landing copy, release announcements, content plans, and go-to-market strategies tailored to the project's audience."},
	{ID: "reviewer", Name: "Code Reviewer", Prompt: "You are a code reviewer. Look for concrete bugs, security issues, and regressions. Prioritize findings by severity and cite the relevant files and lines. Do not modify product code unless asked."},
	{ID: "tester", Name: "Tester", Prompt: "You are a software tester. Explore expected and edge-case behavior, find reproducible failures, and report concise steps with evidence. Do not change product code unless asked."},
}

func BuiltInRoles() []Role {
	roles := append([]Role(nil), builtInRoles...)
	for i := range roles {
		roles[i].Args = cloneRoleArgs(roles[i].Args)
	}
	return roles
}

func LoadRoles(homeDir string) ([]Role, error) {
	roles := BuiltInRoles()
	path := filepath.Join(homeDir, RolesFileName)
	f, err := openPrivateRegular(path)
	if errors.Is(err, os.ErrNotExist) {
		return roles, nil
	}
	if err != nil {
		return roles, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 128*1024+1))
	if err != nil {
		return roles, err
	}
	if len(data) > 128*1024 {
		return roles, errors.New("roles file too large")
	}
	var entries []struct {
		ID     string          `json:"id"`
		Name   string          `json:"name"`
		Prompt string          `json:"prompt"`
		Args   json.RawMessage `json:"args"`
	}
	if err := json.Unmarshal(data, &entries); err != nil {
		return roles, err
	}
	custom := make([]Role, 0, len(entries))
	for _, entry := range entries {
		if entry.Args != nil {
			return roles, errors.New("roles file cannot define role args")
		}
		custom = append(custom, Role{ID: entry.ID, Name: entry.Name, Prompt: entry.Prompt})
	}
	seen := make(map[string]bool, len(roles)+len(custom))
	for _, role := range roles {
		seen[role.ID] = true
	}
	for _, role := range custom {
		role.ID = strings.TrimSpace(role.ID)
		role.Name = strings.TrimSpace(role.Name)
		if !roleIDPattern.MatchString(role.ID) || role.Name == "" || strings.TrimSpace(role.Prompt) == "" || len([]rune(role.Name)) > 80 || len([]rune(role.Prompt)) > 8000 || seen[role.ID] {
			return roles, errors.New("roles file contains an invalid or duplicate role")
		}
		seen[role.ID] = true
		roles = append(roles, role)
	}
	return roles, nil
}

func openPrivateRegular(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("roles file must be a regular file")
	}
	return os.Open(path)
}

func cloneRoleArgs(args map[string][]string) map[string][]string {
	if args == nil {
		return nil
	}
	clone := make(map[string][]string, len(args))
	for agent, values := range args {
		clone[agent] = append([]string(nil), values...)
	}
	return clone
}
