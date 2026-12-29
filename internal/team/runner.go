package team

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/alexpalyan/agent-office/internal/agentbin"
	"github.com/alexpalyan/agent-office/internal/hire"
	"github.com/alexpalyan/agent-office/internal/state"
)

// Runner executes headless local agent turns for persistent project team members.
type Runner struct {
	homeDir   string
	officeBin string
	port      int
	office    *state.Office
	hireSvc   *hire.Service

	mu      sync.Mutex
	running map[string]context.CancelFunc // memberID -> cancel active run
}

// NewRunner creates a headless team runner.
func NewRunner(homeDir, officeBin string, port int, office *state.Office, hireSvc *hire.Service) *Runner {
	return &Runner{
		homeDir:   homeDir,
		officeBin: officeBin,
		port:      port,
		office:    office,
		hireSvc:   hireSvc,
		running:   make(map[string]context.CancelFunc),
	}
}

// IsRunning reports whether memberID currently has an active background turn.
func (r *Runner) IsRunning(memberID string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.running[memberID]
	return ok
}

// Cancel stops an active background turn for memberID (if any).
func (r *Runner) Cancel(memberID string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	cancel, ok := r.running[memberID]
	r.mu.Unlock()
	if ok && cancel != nil {
		cancel()
		return true
	}
	return false
}

// CancelProject stops every active background turn belonging to projectID.
func (r *Runner) CancelProject(projectID string) {
	if r == nil || r.office == nil {
		return
	}
	proj, ok := r.office.GetProject(projectID)
	if !ok {
		return
	}
	for _, m := range proj.Members {
		r.Cancel(m.ID)
	}
}

// StartTask launches a background agent turn for the given task and member.
// It returns an error immediately if the member is already busy.
func (r *Runner) StartTask(proj state.ProjectInfo, member state.TeamMemberInfo, task state.TeamTaskInfo) error {
	if r == nil {
		return fmt.Errorf("team runner unavailable")
	}
	r.mu.Lock()
	if _, busy := r.running[member.ID]; busy {
		r.mu.Unlock()
		return fmt.Errorf("member %s is currently busy", member.Name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	r.running[member.ID] = cancel
	r.mu.Unlock()

	go r.run(ctx, cancel, proj, member, task)
	return nil
}

func (r *Runner) run(ctx context.Context, cancel context.CancelFunc, proj state.ProjectInfo, member state.TeamMemberInfo, task state.TeamTaskInfo) {
	defer func() {
		cancel()
		r.mu.Lock()
		delete(r.running, member.ID)
		r.mu.Unlock()
	}()

	r.office.UpdateMemberStatus(member.ID, "working")
	_ = r.office.UpdateProjectTask(task.ID, "in_progress", "")

	agent := member.Agent
	if agent == "" {
		agent = proj.DefaultAgent
	}
	if agent == "" {
		agent = state.DefaultTeamAgent
	}
	model := member.Model
	if model == "" {
		model = proj.DefaultModel
	}
	if model == "" {
		model = state.DefaultTeamModel
	}

	binPath, err := agentbin.Resolve(agent, "", os.Environ(), exec.LookPath)
	if err != nil {
		msg := fmt.Sprintf("CLI binary for %q is not installed or not in PATH (%v). Install %q CLI or switch this project/member to an installed agent (e.g., codex or claude).", agent, err, agent)
		r.finishFailure(member, task, msg)
		return
	}

	_, resumable := sessionMatchesAgent(agent, member.SessionID)
	rolePrompt := r.buildRolePrompt(proj, member, task)
	userPrompt := buildTaskPrompt(task, member, rolePrompt, !resumable)
	args, err := BuildArgs(agent, model, member.Role, member.SessionID, rolePrompt, userPrompt)
	if err != nil {
		r.finishFailure(member, task, err.Error())
		return
	}

	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Dir = proj.CWD
	if task.Scope != "" {
		scopedDir := filepath.Join(proj.CWD, filepath.FromSlash(task.Scope))
		if info, statErr := os.Stat(scopedDir); statErr == nil && info.IsDir() {
			cmd.Dir = scopedDir
		}
	}
	cmd.Env = append(os.Environ(),
		"AGENT_OFFICE_RUN=0",
		"AGENT_OFFICE_PROJECT_ID="+proj.ID,
		"AGENT_OFFICE_MEMBER_ID="+member.ID,
		"AGENT_OFFICE_ROLE="+member.Role,
		"AGENT_OFFICE_PORT="+fmt.Sprintf("%d", r.port),
		"AGENT_OFFICE_BIN="+r.officeBin,
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	runErr := cmd.Run()
	reply, capturedSID := parseOutput(agent, stdout.String())
	if capturedSID != "" && capturedSID != member.SessionID {
		_ = r.office.UpdateMemberSession(member.ID, capturedSID)
	}
	if runErr != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(reply)
		}
		if detail == "" {
			detail = runErr.Error()
		}
		r.finishFailure(member, task, truncate(detail, 2000))
		return
	}
	if strings.TrimSpace(reply) == "" {
		reply = "(completed with no text output)"
	}
	reply = truncate(strings.TrimSpace(reply), 4000)
	_ = r.office.UpdateProjectTask(task.ID, "done", reply)
	r.office.UpdateMemberStatus(member.ID, "idle")
	r.office.SystemLine(fmt.Sprintf("[%s · %s] %s", proj.Name, member.Name, truncate(reply, 500)))
}

func (r *Runner) finishFailure(member state.TeamMemberInfo, task state.TeamTaskInfo, msg string) {
	_ = r.office.UpdateProjectTask(task.ID, "failed", msg)
	r.office.UpdateMemberStatus(member.ID, "idle")
	r.office.SystemLine(fmt.Sprintf("[%s] %s failed: %s", task.ProjectID, member.Name, truncate(msg, 300)))
}

func (r *Runner) buildRolePrompt(proj state.ProjectInfo, member state.TeamMemberInfo, task state.TeamTaskInfo) string {
	base := ""
	if r.hireSvc != nil {
		if role, ok := r.hireSvc.RoleByID(member.Role); ok {
			base = role.Prompt
		}
	}
	if base == "" {
		base = "You are a team member working on role " + member.Role + "."
	}
	var b strings.Builder
	b.WriteString(base)
	b.WriteString("\n\nProject context:\n")
	b.WriteString("- Project: " + proj.Name + " (id: " + proj.ID + ")\n")
	b.WriteString("- Root directory: " + proj.CWD + "\n")
	b.WriteString("- Your member id: " + member.ID + "\n")
	if scope := task.Scope; scope != "" {
		b.WriteString("- Allowed directory scope: " + scope + " (do NOT edit files outside this directory!)\n")
	} else if member.AssignedScope != "" {
		b.WriteString("- Allowed directory scope: " + member.AssignedScope + " (do NOT edit files outside this directory!)\n")
	}
	if member.Role == "team-lead" {
		bin := r.officeBin
		if bin == "" {
			bin = "agent-office"
		}
		b.WriteString("\nTeam coordination CLI commands:\n")
		b.WriteString("- Inspect roster: " + bin + " team roster --project " + proj.ID + "\n")
		b.WriteString("- Hire missing specialist: " + bin + " team hire --project " + proj.ID + " --role <manager|developer|marketer|reviewer|tester> [--scope <subdir>]\n")
		b.WriteString("- Delegate task: " + bin + " team assign --project " + proj.ID + " --to <memberId|role> --task \"<description>\" [--scope <subdir>]\n")
		b.WriteString("- Wait for task result: " + bin + " team wait --project " + proj.ID + " --task <taskId>\n")
		b.WriteString("- Check all tasks: " + bin + " team status --project " + proj.ID + "\n")
		b.WriteString("Rule: If you need more than one developer, ALWAYS assign each developer a distinct non-overlapping --scope subdirectory.\n")
	}
	return b.String()
}

func buildTaskPrompt(task state.TeamTaskInfo, member state.TeamMemberInfo, rolePrompt string, firstTurn bool) string {
	text := strings.TrimSpace(task.Description)
	if text == "" {
		text = task.Title
	}
	if !firstTurn {
		if task.Scope != "" {
			return fmt.Sprintf("[Scope: %s]\n%s", task.Scope, text)
		}
		return text
	}
	return fmt.Sprintf("Role & Instructions:\n%s\n\nTask:\n%s", rolePrompt, text)
}

// sessionMatchesAgent returns the raw CLI session ID only when sessionID
// belongs to the given agent CLI (preventing cross-agent --resume failures).
func sessionMatchesAgent(agent, sessionID string) (string, bool) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return "", false
	}
	normAgent := strings.ToLower(strings.TrimSpace(agent))
	if normAgent == "antigravity" {
		normAgent = "agy"
	}
	if idx := strings.Index(sid, ":"); idx >= 0 {
		prefix := strings.ToLower(strings.TrimSpace(sid[:idx]))
		raw := strings.TrimSpace(sid[idx+1:])
		if prefix == "antigravity" {
			prefix = "agy"
		}
		if raw == "" || prefix != normAgent {
			return "", false
		}
		return raw, true
	}
	// Unprefixed raw session IDs are only safe to resume for claude JSON sessions.
	if normAgent == "claude" {
		return sid, true
	}
	return "", false
}

// BuildArgs constructs CLI flags for running a headless single turn for agent.
func BuildArgs(agent, model, role, sessionID, rolePrompt, userPrompt string) ([]string, error) {
	rawID, hasMatchingSession := sessionMatchesAgent(agent, sessionID)
	switch strings.ToLower(strings.TrimSpace(agent)) {
	case "agy", "antigravity":
		var args []string
		if model != "" && model != "default" {
			args = append(args, "--model", model)
		}
		if hasMatchingSession {
			args = append(args, "--conversation", rawID)
		}
		args = append(args, "--prompt", userPrompt)
		return args, nil
	case "claude":
		args := []string{"-p", userPrompt, "--output-format", "json"}
		if model != "" && model != "default" {
			args = append(args, "--model", model)
		}
		if hasMatchingSession {
			args = append(args, "--resume", rawID)
		} else if rolePrompt != "" {
			args = append(args, "--append-system-prompt", rolePrompt)
		}
		if role == "developer" {
			args = append(args, "--permission-mode", "acceptEdits")
		}
		return args, nil
	case "codex":
		args := []string{"exec"}
		if hasMatchingSession {
			args = append(args, "resume", rawID)
		}
		if model != "" && model != "default" {
			args = append(args, "-m", model)
		}
		args = append(args, userPrompt)
		return args, nil
	case "gemini":
		var args []string
		if model != "" && model != "default" {
			args = append(args, "-m", model)
		}
		if role == "developer" {
			args = append(args, "--approval-mode", "auto_edit")
		}
		args = append(args, "-p", userPrompt)
		return args, nil
	default:
		return nil, fmt.Errorf("unsupported agent %q", agent)
	}
}

func parseOutput(agent, stdout string) (reply, sessionID string) {
	trimmed := strings.TrimSpace(stdout)
	if strings.ToLower(strings.TrimSpace(agent)) == "claude" && strings.HasPrefix(trimmed, "{") {
		var resp struct {
			Result    string `json:"result"`
			SessionID string `json:"session_id"`
		}
		if json.Unmarshal([]byte(trimmed), &resp) == nil {
			sid := resp.SessionID
			return resp.Result, sid
		}
	}
	return trimmed, ""
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
