package statedb

import (
	"database/sql"
	"errors"
)

// Project represents a persistent project room backed by a local directory.
type Project struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CWD          string `json:"cwd"`
	DefaultAgent string `json:"defaultAgent"`
	DefaultModel string `json:"defaultModel"`
	CreatedAt    int64  `json:"createdAt"`
	ArchivedAt   *int64 `json:"archivedAt,omitempty"`
}

// TeamMember represents a persistent person inside a project room.
type TeamMember struct {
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
	DismissedAt   *int64 `json:"dismissedAt,omitempty"`
}

// TeamTask represents a task delegated within a project room.
type TeamTask struct {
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

func (d *DB) CreateProject(p Project) error {
	if p.CreatedAt == 0 {
		p.CreatedAt = nowMS()
	}
	if p.DefaultAgent == "" {
		p.DefaultAgent = "agy"
	}
	if p.DefaultModel == "" {
		p.DefaultModel = "gemini-4-neon-high"
	}
	_, err := d.sql.Exec(
		`INSERT INTO projects(id,name,cwd,default_agent,default_model,created_at,archived_at) VALUES(?,?,?,?,?,?,NULL)`,
		p.ID, p.Name, p.CWD, p.DefaultAgent, p.DefaultModel, p.CreatedAt,
	)
	return err
}

func scanProject(r interface{ Scan(...any) error }) (*Project, error) {
	var p Project
	var archived sql.NullInt64
	if err := r.Scan(&p.ID, &p.Name, &p.CWD, &p.DefaultAgent, &p.DefaultModel, &p.CreatedAt, &archived); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if archived.Valid {
		v := archived.Int64
		p.ArchivedAt = &v
	}
	return &p, nil
}

func (d *DB) GetProject(id string) (*Project, error) {
	return scanProject(d.sql.QueryRow(
		`SELECT id,name,cwd,default_agent,default_model,created_at,archived_at FROM projects WHERE id=?`, id,
	))
}

func (d *DB) GetProjectByCWD(cwd string) (*Project, error) {
	return scanProject(d.sql.QueryRow(
		`SELECT id,name,cwd,default_agent,default_model,created_at,archived_at FROM projects WHERE cwd=?`, cwd,
	))
}

func (d *DB) ListActiveProjects() ([]Project, error) {
	rows, err := d.sql.Query(
		`SELECT id,name,cwd,default_agent,default_model,created_at,archived_at FROM projects WHERE archived_at IS NULL ORDER BY created_at, id`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (d *DB) UnarchiveProject(id, name string) error {
	_, err := d.sql.Exec(`UPDATE projects SET archived_at=NULL, name=CASE WHEN ?!='' THEN ? ELSE name END WHERE id=?`, name, name, id)
	return err
}

func (d *DB) ArchiveProject(id string, at int64) error {
	if at == 0 {
		at = nowMS()
	}
	res, err := d.sql.Exec(`UPDATE projects SET archived_at=? WHERE id=? AND archived_at IS NULL`, at, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) UpdateProjectDefaults(id, agent, model string) error {
	_, err := d.sql.Exec(`UPDATE projects SET default_agent=?, default_model=? WHERE id=?`, agent, model, id)
	return err
}

func (d *DB) CreateTeamMember(m TeamMember) error {
	if m.CreatedAt == 0 {
		m.CreatedAt = nowMS()
	}
	if m.Agent == "" {
		m.Agent = "agy"
	}
	if m.Model == "" {
		m.Model = "gemini-4-neon-high"
	}
	if m.Status == "" {
		m.Status = "idle"
	}
	if m.HiredBy == "" {
		m.HiredBy = "default"
	}
	lead := 0
	if m.IsDefaultLead {
		lead = 1
	}
	_, err := d.sql.Exec(
		`INSERT INTO team_members(id,project_id,name,role,is_default_lead,agent,model,session_id,assigned_scope,status,hired_by,created_at,dismissed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,NULL)`,
		m.ID, m.ProjectID, m.Name, m.Role, lead, m.Agent, m.Model, m.SessionID, m.AssignedScope, m.Status, m.HiredBy, m.CreatedAt,
	)
	return err
}

func scanTeamMember(r interface{ Scan(...any) error }) (*TeamMember, error) {
	var m TeamMember
	var lead int
	var dismissed sql.NullInt64
	if err := r.Scan(&m.ID, &m.ProjectID, &m.Name, &m.Role, &lead, &m.Agent, &m.Model, &m.SessionID, &m.AssignedScope, &m.Status, &m.HiredBy, &m.CreatedAt, &dismissed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	m.IsDefaultLead = lead != 0
	if dismissed.Valid {
		v := dismissed.Int64
		m.DismissedAt = &v
	}
	return &m, nil
}

func (d *DB) GetTeamMember(id string) (*TeamMember, error) {
	return scanTeamMember(d.sql.QueryRow(
		`SELECT id,project_id,name,role,is_default_lead,agent,model,session_id,assigned_scope,status,hired_by,created_at,dismissed_at FROM team_members WHERE id=?`, id,
	))
}

func (d *DB) GetTeamMemberBySession(sessionID string) (*TeamMember, error) {
	if sessionID == "" {
		return nil, ErrNotFound
	}
	return scanTeamMember(d.sql.QueryRow(
		`SELECT id,project_id,name,role,is_default_lead,agent,model,session_id,assigned_scope,status,hired_by,created_at,dismissed_at FROM team_members WHERE session_id=? AND dismissed_at IS NULL ORDER BY created_at DESC LIMIT 1`, sessionID,
	))
}

func (d *DB) ListActiveTeamMembers(projectID string) ([]TeamMember, error) {
	rows, err := d.sql.Query(
		`SELECT id,project_id,name,role,is_default_lead,agent,model,session_id,assigned_scope,status,hired_by,created_at,dismissed_at FROM team_members WHERE project_id=? AND dismissed_at IS NULL ORDER BY is_default_lead DESC, created_at, id`, projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamMember{}
	for rows.Next() {
		m, err := scanTeamMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

func (d *DB) ListAllActiveTeamMembers() ([]TeamMember, error) {
	rows, err := d.sql.Query(
		`SELECT id,project_id,name,role,is_default_lead,agent,model,session_id,assigned_scope,status,hired_by,created_at,dismissed_at FROM team_members WHERE dismissed_at IS NULL ORDER BY project_id, is_default_lead DESC, created_at, id`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamMember{}
	for rows.Next() {
		m, err := scanTeamMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

func (d *DB) UpdateTeamMemberSession(id, sessionID string) error {
	_, err := d.sql.Exec(`UPDATE team_members SET session_id=? WHERE id=?`, sessionID, id)
	return err
}

func (d *DB) UpdateTeamMemberStatus(id, status string) error {
	_, err := d.sql.Exec(`UPDATE team_members SET status=? WHERE id=?`, status, id)
	return err
}

func (d *DB) UpdateTeamMemberScope(id, scope string) error {
	_, err := d.sql.Exec(`UPDATE team_members SET assigned_scope=? WHERE id=?`, scope, id)
	return err
}

func (d *DB) UpdateTeamMemberAgentModel(id, agent, model string) error {
	_, err := d.sql.Exec(`UPDATE team_members SET agent=?, model=? WHERE id=?`, agent, model, id)
	return err
}

func (d *DB) DismissTeamMember(id string, at int64) error {
	if at == 0 {
		at = nowMS()
	}
	res, err := d.sql.Exec(`UPDATE team_members SET dismissed_at=?, status='idle' WHERE id=? AND dismissed_at IS NULL`, at, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) CreateTeamTask(t TeamTask) error {
	now := nowMS()
	if t.CreatedAt == 0 {
		t.CreatedAt = now
	}
	if t.UpdatedAt == 0 {
		t.UpdatedAt = now
	}
	if t.Status == "" {
		t.Status = "pending"
	}
	if t.CreatedBy == "" {
		t.CreatedBy = "user"
	}
	_, err := d.sql.Exec(
		`INSERT INTO team_tasks(id,project_id,title,description,assigned_member_id,scope,created_by,status,result,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.ProjectID, t.Title, t.Description, t.AssignedMemberID, t.Scope, t.CreatedBy, t.Status, t.Result, t.CreatedAt, t.UpdatedAt,
	)
	return err
}

func scanTeamTask(r interface{ Scan(...any) error }) (*TeamTask, error) {
	var t TeamTask
	if err := r.Scan(&t.ID, &t.ProjectID, &t.Title, &t.Description, &t.AssignedMemberID, &t.Scope, &t.CreatedBy, &t.Status, &t.Result, &t.CreatedAt, &t.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &t, nil
}

func (d *DB) GetTeamTask(id string) (*TeamTask, error) {
	return scanTeamTask(d.sql.QueryRow(
		`SELECT id,project_id,title,description,assigned_member_id,scope,created_by,status,result,created_at,updated_at FROM team_tasks WHERE id=?`, id,
	))
}

func (d *DB) ListProjectTasks(projectID string) ([]TeamTask, error) {
	rows, err := d.sql.Query(
		`SELECT id,project_id,title,description,assigned_member_id,scope,created_by,status,result,created_at,updated_at FROM team_tasks WHERE project_id=? ORDER BY created_at DESC LIMIT 200`, projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamTask{}
	for rows.Next() {
		t, err := scanTeamTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (d *DB) UpdateTeamTask(id, status, result string, at int64) error {
	if at == 0 {
		at = nowMS()
	}
	_, err := d.sql.Exec(
		`UPDATE team_tasks SET status=?, result=?, updated_at=? WHERE id=?`,
		status, result, at, id,
	)
	return err
}

// ResetStaleRunningState clears orphaned working/in_progress rows left over after a server restart.
func (d *DB) ResetStaleRunningState(at int64) error {
	if at == 0 {
		at = nowMS()
	}
	if _, err := d.sql.Exec(`UPDATE team_members SET status='idle' WHERE status='working' AND dismissed_at IS NULL`); err != nil {
		return err
	}
	_, err := d.sql.Exec(
		`UPDATE team_tasks SET status='failed', result='interrupted by server restart', updated_at=? WHERE status='in_progress'`,
		at,
	)
	return err
}
