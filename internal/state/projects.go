package state

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/alexpalyan/agent-office/internal/statedb"
)

const (
	DefaultTeamAgent = "agy"
	DefaultTeamModel = "gemini-4-neon-high"
)

var (
	ErrUnknownRole = errors.New("unknown-role")
	validTeamRoles = map[string]bool{
		"team-lead": true,
		"manager":   true,
		"developer": true,
		"marketer":  true,
		"reviewer":  true,
		"tester":    true,
	}
)

// ProjectInfo is the public project room snapshot sent over HTTP/WS.
type ProjectInfo struct {
	ID           string           `json:"id"`
	Name         string           `json:"name"`
	CWD          string           `json:"cwd"`
	Order        int              `json:"order"`
	DefaultAgent string           `json:"defaultAgent"`
	DefaultModel string           `json:"defaultModel"`
	Members      []TeamMemberInfo `json:"members"`
	Tasks        []TeamTaskInfo   `json:"tasks,omitempty"`
}

// TeamMemberInfo describes a persistent person inside a project room.
type TeamMemberInfo struct {
	ID            string `json:"id"`
	ProjectID     string `json:"projectId"`
	Name          string `json:"name"`
	Role          string `json:"role"`
	IsDefaultLead bool   `json:"isDefaultLead"`
	Agent         string `json:"agent"`
	Model         string `json:"model"`
	SessionID     string `json:"sessionId,omitempty"`
	AssignedScope string `json:"assignedScope,omitempty"`
	Status        string `json:"status"`
	HiredBy       string `json:"hiredBy"`
	CreatedAt     int64  `json:"createdAt"`
}

// TeamTaskInfo describes a delegated task in a project room.
type TeamTaskInfo struct {
	ID               string `json:"id"`
	ProjectID        string `json:"projectId"`
	Title            string `json:"title"`
	Description      string `json:"description"`
	AssignedMemberID string `json:"assignedMemberId,omitempty"`
	Scope            string `json:"scope,omitempty"`
	CreatedBy        string `json:"createdBy"`
	Status           string `json:"status"`
	Result           string `json:"result,omitempty"`
	CreatedAt        int64  `json:"createdAt"`
	UpdatedAt        int64  `json:"updatedAt"`
}

// ResolveProjectRoot walks up from cwd looking for a .git directory/file.
// Falls back to cleaned cwd when no git root is found.
func ResolveProjectRoot(cwd string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ""
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		abs = filepath.Clean(cwd)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	cur := abs
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs
		}
		cur = parent
	}
}

func newShortID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func defaultRoleName(role string, existingCount int) string {
	var base string
	switch role {
	case "team-lead":
		return "Team Lead"
	case "manager":
		base = "Manager"
	case "developer":
		base = "Developer"
	case "marketer":
		base = "Marketer"
	case "reviewer":
		base = "Reviewer"
	case "tester":
		base = "Tester"
	default:
		base = strings.Title(strings.ReplaceAll(role, "-", " ")) //nolint:staticcheck
	}
	if existingCount <= 0 {
		return base
	}
	return fmt.Sprintf("%s %d", base, existingCount+1)
}

func toProjectInfo(p statedb.Project, order int, members []statedb.TeamMember, tasks []statedb.TeamTask) ProjectInfo {
	outMembers := make([]TeamMemberInfo, 0, len(members))
	for _, m := range members {
		outMembers = append(outMembers, toTeamMemberInfo(m))
	}
	outTasks := make([]TeamTaskInfo, 0, len(tasks))
	for _, t := range tasks {
		outTasks = append(outTasks, toTeamTaskInfo(t))
	}
	return ProjectInfo{
		ID:           p.ID,
		Name:         p.Name,
		CWD:          p.CWD,
		Order:        order,
		DefaultAgent: p.DefaultAgent,
		DefaultModel: p.DefaultModel,
		Members:      outMembers,
		Tasks:        outTasks,
	}
}

func toTeamMemberInfo(m statedb.TeamMember) TeamMemberInfo {
	return TeamMemberInfo{
		ID:            m.ID,
		ProjectID:     m.ProjectID,
		Name:          m.Name,
		Role:          m.Role,
		IsDefaultLead: m.IsDefaultLead,
		Agent:         m.Agent,
		Model:         m.Model,
		SessionID:     m.SessionID,
		AssignedScope: m.AssignedScope,
		Status:        m.Status,
		HiredBy:       m.HiredBy,
		CreatedAt:     m.CreatedAt,
	}
}

func toTeamTaskInfo(t statedb.TeamTask) TeamTaskInfo {
	return TeamTaskInfo{
		ID:               t.ID,
		ProjectID:        t.ProjectID,
		Title:            t.Title,
		Description:      t.Description,
		AssignedMemberID: t.AssignedMemberID,
		Scope:            t.Scope,
		CreatedBy:        t.CreatedBy,
		Status:           t.Status,
		Result:           t.Result,
		CreatedAt:        t.CreatedAt,
		UpdatedAt:        t.UpdatedAt,
	}
}

// AttachStateDB binds state.db and loads active projects + non-dismissed members.
func (o *Office) AttachStateDB(db *statedb.DB) error {
	if db == nil {
		return nil
	}
	_ = db.ResetStaleRunningState(time.Now().UnixMilli())
	o.mu.Lock()
	o.stateDB = db
	o.mu.Unlock()
	return o.ReloadProjects()
}

// ReloadProjects reads active projects and team members from state.db into memory.
func (o *Office) ReloadProjects() error {
	o.mu.Lock()
	db := o.stateDB
	o.mu.Unlock()
	if db == nil {
		return nil
	}
	projects, err := db.ListActiveProjects()
	if err != nil {
		return err
	}
	list := make([]ProjectInfo, 0, len(projects))
	byID := make(map[string]ProjectInfo, len(projects))
	byCWD := make(map[string]string, len(projects))
	memberBySession := make(map[string]TeamMemberInfo)
	for i, p := range projects {
		members, err := db.ListActiveTeamMembers(p.ID)
		if err != nil {
			return err
		}
		tasks, err := db.ListProjectTasks(p.ID)
		if err != nil {
			return err
		}
		info := toProjectInfo(p, i+1, members, tasks)
		list = append(list, info)
		byID[p.ID] = info
		byCWD[p.CWD] = p.ID
		for _, m := range info.Members {
			if m.SessionID != "" {
				memberBySession[m.SessionID] = m
			}
		}
	}
	o.mu.Lock()
	o.projects = list
	o.projectByID = byID
	o.projectByCWD = byCWD
	o.memberBySession = memberBySession
	o.mu.Unlock()
	return nil
}

// ProjectsSnapshot returns a copy of all active project rooms and their rosters.
func (o *Office) ProjectsSnapshot() []ProjectInfo {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make([]ProjectInfo, 0, len(o.projects))
	for _, p := range o.projects {
		cp := p
		cp.Members = append([]TeamMemberInfo(nil), p.Members...)
		cp.Tasks = append([]TeamTaskInfo(nil), p.Tasks...)
		out = append(out, cp)
	}
	return out
}

// GetProject returns a copy of a single active project.
func (o *Office) GetProject(id string) (ProjectInfo, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	p, ok := o.projectByID[id]
	if !ok {
		return ProjectInfo{}, false
	}
	p.Members = append([]TeamMemberInfo(nil), p.Members...)
	p.Tasks = append([]TeamTaskInfo(nil), p.Tasks...)
	return p, true
}

// BroadcastProjectsCatalog emits projects_catalog to connected clients.
func (o *Office) BroadcastProjectsCatalog() {
	if o.broadcast == nil {
		return
	}
	o.broadcast(map[string]any{
		"type":      "projects_catalog",
		"projects":  o.ProjectsSnapshot(),
		"timestamp": time.Now().UnixMilli(),
	})
}

// EnsureProject creates (or unarchives) a project room for cwd with a default Team Lead.
func (o *Office) EnsureProject(cwd, name, defaultAgent, defaultModel string) (ProjectInfo, bool, error) {
	root := ResolveProjectRoot(cwd)
	if root == "" {
		return ProjectInfo{}, false, errors.New("cwd is required")
	}
	if strings.TrimSpace(name) == "" {
		name = filepath.Base(root)
	}
	if strings.TrimSpace(defaultAgent) == "" {
		defaultAgent = DefaultTeamAgent
	}
	if strings.TrimSpace(defaultModel) == "" {
		defaultModel = DefaultTeamModel
	}

	o.mu.Lock()
	if id, ok := o.projectByCWD[root]; ok {
		p := o.projectByID[id]
		o.mu.Unlock()
		return p, false, nil
	}
	db := o.stateDB
	o.mu.Unlock()
	if db == nil {
		return ProjectInfo{}, false, errors.New("state db unavailable")
	}

	created := false
	existing, err := db.GetProjectByCWD(root)
	var projID string
	if errors.Is(err, statedb.ErrNotFound) {
		projID = newShortID("proj")
		if err := db.CreateProject(statedb.Project{
			ID:           projID,
			Name:         name,
			CWD:          root,
			DefaultAgent: defaultAgent,
			DefaultModel: defaultModel,
		}); err != nil {
			return ProjectInfo{}, false, err
		}
		created = true
	} else if err != nil {
		return ProjectInfo{}, false, err
	} else {
		projID = existing.ID
		if existing.ArchivedAt != nil {
			_ = db.UnarchiveProject(projID, name)
			created = true
		}
	}

	// Guarantee a default Team Lead exists for every project.
	members, err := db.ListActiveTeamMembers(projID)
	if err != nil {
		return ProjectInfo{}, false, err
	}
	hasLead := false
	for _, m := range members {
		if m.IsDefaultLead {
			hasLead = true
			break
		}
	}
	if !hasLead {
		if err := db.CreateTeamMember(statedb.TeamMember{
			ID:            newShortID("mem"),
			ProjectID:     projID,
			Name:          "Team Lead",
			Role:          "team-lead",
			IsDefaultLead: true,
			Agent:         defaultAgent,
			Model:         defaultModel,
			Status:        "idle",
			HiredBy:       "default",
		}); err != nil {
			return ProjectInfo{}, false, err
		}
		created = true
	}

	if err := o.ReloadProjects(); err != nil {
		return ProjectInfo{}, false, err
	}
	if created {
		o.BroadcastProjectsCatalog()
	}
	info, _ := o.GetProject(projID)
	return info, created, nil
}

// ArchiveProject archives a project room.
func (o *Office) ArchiveProject(id string) error {
	o.mu.Lock()
	db := o.stateDB
	o.mu.Unlock()
	if db == nil {
		return errors.New("state db unavailable")
	}
	if err := db.ArchiveProject(id, time.Now().UnixMilli()); err != nil {
		return err
	}
	if err := o.ReloadProjects(); err != nil {
		return err
	}
	o.BroadcastProjectsCatalog()
	return nil
}

// HireMember adds a new persistent person to a project room, enforcing folder
// scope isolation when multiple developers are present.
func (o *Office) HireMember(projectID, role, name, agent, model, rawScope, hiredBy string) (TeamMemberInfo, error) {
	role = strings.TrimSpace(strings.ToLower(role))
	if role == "" {
		return TeamMemberInfo{}, errors.New("role is required")
	}
	if !validTeamRoles[role] {
		return TeamMemberInfo{}, fmt.Errorf("%w: %q", ErrUnknownRole, role)
	}
	proj, ok := o.GetProject(projectID)
	if !ok {
		return TeamMemberInfo{}, statedb.ErrNotFound
	}
	scope, err := NormalizeScope(proj.CWD, rawScope)
	if err != nil {
		return TeamMemberInfo{}, err
	}
	if role == "developer" {
		if err := ValidateDeveloperScope(proj.Members, "", scope); err != nil {
			return TeamMemberInfo{}, err
		}
	}
	if agent == "" {
		agent = proj.DefaultAgent
	}
	if model == "" {
		model = proj.DefaultModel
	}
	if hiredBy == "" {
		hiredBy = "user"
	}
	sameRole := 0
	for _, m := range proj.Members {
		if m.Role == role {
			sameRole++
		}
	}
	if strings.TrimSpace(name) == "" {
		name = defaultRoleName(role, sameRole)
	}

	o.mu.Lock()
	db := o.stateDB
	o.mu.Unlock()
	if db == nil {
		return TeamMemberInfo{}, errors.New("state db unavailable")
	}
	rec := statedb.TeamMember{
		ID:            newShortID("mem"),
		ProjectID:     projectID,
		Name:          strings.TrimSpace(name),
		Role:          role,
		IsDefaultLead: false,
		Agent:         agent,
		Model:         model,
		AssignedScope: scope,
		Status:        "idle",
		HiredBy:       hiredBy,
		CreatedAt:     time.Now().UnixMilli(),
	}
	if err := db.CreateTeamMember(rec); err != nil {
		return TeamMemberInfo{}, err
	}
	if err := o.ReloadProjects(); err != nil {
		return TeamMemberInfo{}, err
	}
	o.BroadcastProjectsCatalog()
	return toTeamMemberInfo(rec), nil
}

// DismissMember explicitly removes a person from a project room ("Звільнити").
// For the default Team Lead, it resets their linked session instead of removing
// the lead slot so every project always retains a Team Lead.
func (o *Office) DismissMember(projectID, memberID string) (member TeamMemberInfo, resetOnly bool, err error) {
	proj, ok := o.GetProject(projectID)
	if !ok {
		return TeamMemberInfo{}, false, statedb.ErrNotFound
	}
	var target *TeamMemberInfo
	for i := range proj.Members {
		if proj.Members[i].ID == memberID {
			cp := proj.Members[i]
			target = &cp
			break
		}
	}
	if target == nil {
		return TeamMemberInfo{}, false, statedb.ErrNotFound
	}
	o.mu.Lock()
	db := o.stateDB
	o.mu.Unlock()
	if db == nil {
		return TeamMemberInfo{}, false, errors.New("state db unavailable")
	}

	nowMs := time.Now().UnixMilli()
	if target.IsDefaultLead {
		resetOnly = true
		if err := db.UpdateTeamMemberSession(target.ID, ""); err != nil {
			return TeamMemberInfo{}, true, err
		}
		_ = db.UpdateTeamMemberStatus(target.ID, "idle")
	} else {
		if err := db.DismissTeamMember(target.ID, nowMs); err != nil {
			return TeamMemberInfo{}, false, err
		}
	}

	// End linked office session on explicit dismissal only.
	if target.SessionID != "" {
		o.mu.Lock()
		var endedEv map[string]any
		if s := o.sessions[target.SessionID]; s != nil {
			o.endSessionLocked(s, "dismissed", nowMs)
			endedEv = o.sessionEventLocked(s, "session_ended", nowMs)
		}
		bcast := o.broadcast
		o.mu.Unlock()
		if endedEv != nil && bcast != nil {
			bcast(endedEv)
		}
	}

	_ = o.ReloadProjects()
	o.mu.Lock()
	bcast := o.broadcast
	o.mu.Unlock()
	if bcast != nil {
		bcast(map[string]any{
			"type":      "member_dismissed",
			"projectId": projectID,
			"memberId":  memberID,
			"sessionId": target.SessionID,
			"resetOnly": resetOnly,
			"timestamp": nowMs,
		})
	}
	o.BroadcastProjectsCatalog()
	return *target, resetOnly, nil
}

// UpdateMemberSession binds a live session ID to a team member.
func (o *Office) UpdateMemberSession(memberID, sessionID string) error {
	o.mu.Lock()
	db := o.stateDB
	o.mu.Unlock()
	if db == nil {
		return nil
	}
	if err := db.UpdateTeamMemberSession(memberID, sessionID); err != nil {
		return err
	}
	return o.ReloadProjects()
}

// UpdateMemberStatus persists a team member's status and broadcasts the updated catalog.
func (o *Office) UpdateMemberStatus(memberID, status string) {
	o.mu.Lock()
	db := o.stateDB
	o.mu.Unlock()
	if db == nil {
		return
	}
	_ = db.UpdateTeamMemberStatus(memberID, status)
	_ = o.ReloadProjects()
	o.BroadcastProjectsCatalog()
}

// CreateProjectTask creates a persistent task for a project and optionally validates
// developer folder scope.
func (o *Office) CreateProjectTask(projectID, targetMemberID, title, description, rawScope, createdBy string) (TeamTaskInfo, error) {
	proj, ok := o.GetProject(projectID)
	if !ok {
		return TeamTaskInfo{}, statedb.ErrNotFound
	}
	scope, err := NormalizeScope(proj.CWD, rawScope)
	if err != nil {
		return TeamTaskInfo{}, err
	}
	o.mu.Lock()
	db := o.stateDB
	o.mu.Unlock()
	if db == nil {
		return TeamTaskInfo{}, errors.New("state db unavailable")
	}

	if targetMemberID != "" {
		for _, m := range proj.Members {
			if m.ID == targetMemberID && m.Role == "developer" && scope != "" {
				if err := ValidateDeveloperScope(proj.Members, m.ID, scope); err != nil {
					return TeamTaskInfo{}, err
				}
				if err := db.UpdateTeamMemberScope(m.ID, scope); err != nil {
					return TeamTaskInfo{}, err
				}
				break
			}
		}
	}
	if strings.TrimSpace(title) == "" {
		title = clampStr(strings.SplitN(strings.TrimSpace(description), "\n", 2)[0], 80)
	}
	if title == "" {
		title = "Task"
	}
	now := time.Now().UnixMilli()
	rec := statedb.TeamTask{
		ID:               newShortID("task"),
		ProjectID:        projectID,
		Title:            title,
		Description:      description,
		AssignedMemberID: targetMemberID,
		Scope:            scope,
		CreatedBy:        createdBy,
		Status:           "pending",
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := db.CreateTeamTask(rec); err != nil {
		return TeamTaskInfo{}, err
	}
	_ = o.ReloadProjects()
	o.BroadcastProjectsCatalog()
	return toTeamTaskInfo(rec), nil
}

// UpdateProjectTask updates task status/result and broadcasts projects_catalog.
func (o *Office) UpdateProjectTask(taskID, status, result string) error {
	o.mu.Lock()
	db := o.stateDB
	o.mu.Unlock()
	if db == nil {
		return nil
	}
	if err := db.UpdateTeamTask(taskID, status, result, time.Now().UnixMilli()); err != nil {
		return err
	}
	_ = o.ReloadProjects()
	o.BroadcastProjectsCatalog()
	return nil
}

// ResolveMemberForProject finds a team member by ID, exact role (preferring idle), or name.
func (o *Office) ResolveMemberForProject(projectID, selector string) (TeamMemberInfo, bool) {
	proj, ok := o.GetProject(projectID)
	if !ok {
		return TeamMemberInfo{}, false
	}
	sel := strings.TrimSpace(strings.ToLower(selector))
	if sel == "" {
		for _, m := range proj.Members {
			if m.IsDefaultLead {
				return m, true
			}
		}
		return TeamMemberInfo{}, false
	}
	for _, m := range proj.Members {
		if m.ID == selector {
			return m, true
		}
	}
	var matches []TeamMemberInfo
	for _, m := range proj.Members {
		if strings.ToLower(m.Role) == sel || strings.ToLower(m.Name) == sel {
			matches = append(matches, m)
		}
	}
	if len(matches) == 0 {
		return TeamMemberInfo{}, false
	}
	sort.SliceStable(matches, func(i, j int) bool {
		return matches[i].Status == "idle" && matches[j].Status != "idle"
	})
	return matches[0], true
}

func (o *Office) isPersistentMemberSessionLocked(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	_, ok := o.memberBySession[sessionID]
	return ok
}

// syncSessionProject attaches a local session with a cwd to its project room.
// Serialized with projectSyncMu so concurrent hooks cannot create duplicate members.
// Called without holding o.mu.
func (o *Office) syncSessionProject(sessionID, cwd, client, model string) {
	if cwd == "" || sessionID == "" {
		return
	}
	o.projectSyncMu.Lock()
	defer o.projectSyncMu.Unlock()

	o.mu.Lock()
	db := o.stateDB
	_, alreadyBound := o.memberBySession[sessionID]
	if db == nil {
		o.mu.Unlock()
		return
	}
	o.mu.Unlock()

	if alreadyBound {
		return
	}
	proj, _, err := o.EnsureProject(cwd, "", "", "")
	if err != nil {
		return
	}
	// Bind to this project's existing session or create a persistent member for it.
	if existing, err := db.GetTeamMemberBySession(sessionID); err == nil && existing != nil {
		o.mu.Lock()
		if s := o.sessions[sessionID]; s != nil {
			s.ProjectID = existing.ProjectID
			s.MemberID = existing.ID
		}
		o.mu.Unlock()
		return
	}
	// Attach first external session of a project to the default Team Lead if unbound;
	// otherwise create a dedicated persistent developer person for this chat.
	var boundMemberID string
	for _, m := range proj.Members {
		if m.IsDefaultLead && m.SessionID == "" {
			if err := db.UpdateTeamMemberSession(m.ID, sessionID); err == nil {
				boundMemberID = m.ID
			}
			break
		}
	}
	if boundMemberID == "" {
		agent := client
		if agent == "" {
			agent = "claude"
		}
		if agent == "antigravity" {
			agent = "agy"
		}
		if model == "" {
			model = proj.DefaultModel
		}
		rec := statedb.TeamMember{
			ID:        newShortID("mem"),
			ProjectID: proj.ID,
			Name:      defaultRoleName("developer", len(proj.Members)),
			Role:      "developer",
			Agent:     agent,
			Model:     model,
			SessionID: sessionID,
			Status:    "idle",
			HiredBy:   "chat",
		}
		if err := db.CreateTeamMember(rec); err == nil {
			boundMemberID = rec.ID
		}
	}
	o.mu.Lock()
	if s := o.sessions[sessionID]; s != nil {
		s.ProjectID = proj.ID
		s.MemberID = boundMemberID
	}
	o.mu.Unlock()
	_ = o.ReloadProjects()
	o.BroadcastProjectsCatalog()
}
