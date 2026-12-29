package hire

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/alexpalyan/agent-office/internal/agentbin"
)

const (
	DefaultAgent = "agy"
	DefaultModel = "gemini-4-neon-high"
)

type Model struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Efforts       []string          `json:"efforts,omitempty"`
	DefaultEffort string            `json:"defaultEffort,omitempty"`
	VariantIDs    map[string]string `json:"-"`
}

type Agent struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Available bool    `json:"available"`
	Models    []Model `json:"models"`
}

type Options struct {
	Available        bool    `json:"available"`
	ModelsRefreshing bool    `json:"modelsRefreshing,omitempty"`
	Reason           string  `json:"reason,omitempty"`
	DefaultAgent     string  `json:"defaultAgent"`
	DefaultModel     string  `json:"defaultModel"`
	Agents           []Agent `json:"agents"`
	Roles            []Role  `json:"roles"`
}

type Dependencies struct {
	LookPath          func(string) (string, error)
	Now               func() time.Time
	CodexModels       func() ([]Model, error)
	AgyModels         func(context.Context) ([]Model, error)
	AgentBinOverrides map[string]string
}

type Service struct {
	homeDir          string
	deps             Dependencies
	modelsMu         sync.RWMutex
	models           map[string][]Model
	agyRefreshAt     time.Time
	agyRefreshing    bool
	agyRefreshDone   chan struct{}
	agyRefreshErr    error
	agyModelsLoaded  bool
	agyRefreshFailed bool
	agyFailureLogged bool
	codexWarn        sync.Once
}

type agentSpec struct {
	id     string
	name   string
	binary string
	models []Model
}

var claudeEfforts = []string{"low", "medium", "high", "max"}

var agentSpecs = []agentSpec{
	{
		id:     "agy",
		name:   "Antigravity",
		binary: "agy",
		models: []Model{
			{ID: "gemini-4-neon-high", Name: "Gemini 4 Neon (High)"},
			{ID: "default", Name: "Default"},
		},
	},
	{
		id:     "claude",
		name:   "Claude Code",
		binary: "claude",
		models: []Model{
			{ID: "default", Name: "Default", Efforts: append([]string{"default"}, claudeEfforts...)},
			{ID: "opus", Name: "Opus", Efforts: append([]string{"default"}, claudeEfforts...)},
			{ID: "sonnet", Name: "Sonnet", Efforts: append([]string{"default"}, claudeEfforts...)},
			{ID: "haiku", Name: "Haiku", Efforts: append([]string{"default"}, claudeEfforts...)},
		},
	},
	{
		id:     "codex",
		name:   "Codex",
		binary: "codex",
		models: []Model{
			{ID: "default", Name: "Default"},
			{ID: "gpt-6.3-astra", Name: "GPT-6.3-Astra"},
			{ID: "gpt-6.2-astra", Name: "GPT-6.2-Astra"},
			{ID: "gpt-6.2-sol", Name: "GPT-6.2-Sol"},
		},
	},
	{
		id:     "gemini",
		name:   "Gemini CLI",
		binary: "gemini",
		models: []Model{
			{ID: "default", Name: "Default"},
			{ID: "gemini-3-pro-preview", Name: "Gemini Pro"},
			{ID: "gemini-3-flash-preview", Name: "Gemini Flash"},
		},
	},
}

func NewService(homeDir string, deps Dependencies) *Service {
	if deps.LookPath == nil {
		deps.LookPath = exec.LookPath
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.CodexModels == nil {
		deps.CodexModels = readCodexModels
	}
	if deps.AgyModels == nil {
		deps.AgyModels = func(ctx context.Context) ([]Model, error) {
			path, err := agentbin.Resolve("agy", deps.AgentBinOverrides["agy"], os.Environ(), deps.LookPath)
			if err != nil {
				return nil, err
			}
			return readAgyModels(ctx, path)
		}
	}
	models := make(map[string][]Model, len(agentSpecs))
	for _, spec := range agentSpecs {
		models[spec.id] = cloneModels(spec.models)
	}
	s := &Service{homeDir: homeDir, deps: deps, models: models}
	s.scheduleAgyRefresh(true)
	return s
}

func (s *Service) Options() Options {
	s.refreshCodexModels()
	s.scheduleAgyRefresh(false)
	roles, err := LoadRoles(s.homeDir)
	if err != nil || len(roles) == 0 {
		roles = BuiltInRoles()
	}
	s.modelsMu.RLock()
	refreshing := s.agyRefreshing
	modelsByAgent := make(map[string][]Model, len(s.models))
	for k, v := range s.models {
		modelsByAgent[k] = cloneModels(v)
	}
	s.modelsMu.RUnlock()

	agents := make([]Agent, 0, len(agentSpecs))
	anyAvailable := false
	for _, spec := range agentSpecs {
		_, resolveErr := agentbin.Resolve(spec.id, s.deps.AgentBinOverrides[spec.id], os.Environ(), s.deps.LookPath)
		available := resolveErr == nil
		if available {
			anyAvailable = true
		}
		models := modelsByAgent[spec.id]
		if len(models) == 0 {
			models = fallbackModels(spec.id)
		}
		agents = append(agents, Agent{ID: spec.id, Name: spec.name, Available: available, Models: models})
	}
	out := Options{
		Available:        anyAvailable,
		ModelsRefreshing: refreshing,
		DefaultAgent:     DefaultAgent,
		DefaultModel:     DefaultModel,
		Agents:           agents,
		Roles:            roles,
	}
	if !anyAvailable {
		out.Reason = "agent-unavailable"
	}
	return out
}

func (s *Service) LoadRoles() []Role {
	roles, err := LoadRoles(s.homeDir)
	if err != nil || len(roles) == 0 {
		return BuiltInRoles()
	}
	return roles
}

func (s *Service) RoleByID(id string) (Role, bool) {
	for _, r := range s.LoadRoles() {
		if r.ID == id {
			return r, true
		}
	}
	return Role{}, false
}

func findSpec(id string) (agentSpec, bool) {
	for _, spec := range agentSpecs {
		if spec.id == id {
			return spec, true
		}
	}
	return agentSpec{}, false
}
