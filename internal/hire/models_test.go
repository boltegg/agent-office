package hire

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseCodexModelsFiltersAndSortsByPriority(t *testing.T) {
	data := []byte(`{"models":[
		{"slug":"gpt-hidden","display_name":"Hidden","visibility":"hide","priority":0},
		{"slug":"gpt-later","display_name":"Later","visibility":"list","priority":9},
		{"slug":"gpt-first","display_name":"First","visibility":"list","priority":1},
		{"slug":"bad/id","display_name":"Invalid","visibility":"list","priority":0},
		{"slug":"gpt-tied","display_name":"Tied","visibility":"list","priority":1,
		 "supported_reasoning_levels":["low",{"effort":"high"}],"default_reasoning_level":"low"}
	]}`)
	got, err := parseCodexModels(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []Model{
		{ID: "default", Name: "Default"},
		{ID: "gpt-first", Name: "First"},
		{ID: "gpt-tied", Name: "Tied", Efforts: []string{"default", "low", "high"}, DefaultEffort: "low"},
		{ID: "gpt-later", Name: "Later"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("models = %#v, want %#v", got, want)
	}
}

func TestBrokenCodexCacheUsesBuiltInModels(t *testing.T) {
	if _, err := parseCodexModels([]byte(`{"models":[`)); err == nil {
		t.Fatal("malformed cache parsed successfully")
	}
	s := &Service{
		models: map[string][]Model{"codex": fallbackModels("codex")},
		deps:   Dependencies{CodexModels: func() ([]Model, error) { return nil, os.ErrInvalid }},
	}
	s.refreshCodexModels()
	if got := s.modelsFor("codex"); !reflect.DeepEqual(got, fallbackModels("codex")) {
		t.Fatalf("fallback models = %#v", got)
	}
}

func TestParseAgyModelsSkipsFetchingLineAndKeepsDefaultFirst(t *testing.T) {
	got, err := parseAgyModels("Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\ngemini-4-neon-low\tGemini 4 Neon (Low)\ngemini-pro-orchestrator-neon\tOrchestrator Neon\n")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].ID != "default" || got[1].ID != "gemini-4-neon" || got[1].Name != "Gemini 4 Neon" || !reflect.DeepEqual(got[1].Efforts, []string{"low", "high"}) || got[1].DefaultEffort != "low" {
		t.Fatalf("grouped AGY model = %#v", got[1])
	}
	if got[1].VariantIDs["high"] != "gemini-4-neon-high" {
		t.Fatalf("high variant not retained: %#v", got[1].VariantIDs)
	}
	if got[2].ID != "gemini-pro-orchestrator-neon" || len(got[2].Efforts) != 0 {
		t.Fatalf("orchestrator should remain separate: %#v", got[2])
	}
	if _, err := parseAgyModels("Fetching available models...\n\n"); err == nil {
		t.Fatal("empty output accepted")
	}
}

func TestParseAgyHeliumVariants(t *testing.T) {
	got, err := parseAgyModels("gemini-helium-high\tGemini Helium (High)\ngemini-helium-xhigh\tGemini Helium (Extra High)\ngemini-helium-medium\tGemini Helium (Medium)\ngemini-helium-low\tGemini Helium (Low)\n")
	if err != nil {
		t.Fatal(err)
	}
	wantEfforts := []string{"low", "medium", "high", "xhigh"}
	if len(got) != 2 || got[1].ID != "gemini-helium" || got[1].Name != "Gemini Helium" || !reflect.DeepEqual(got[1].Efforts, wantEfforts) || got[1].DefaultEffort != "medium" {
		t.Fatalf("got = %#v", got)
	}
}

func TestAgyRefreshTimeoutLogsAndFallbackKeepsNeonHigh(t *testing.T) {
	var output bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(prev)

	service := &Service{
		models:        map[string][]Model{"agy": fallbackModels("agy")},
		agyRefreshing: true,
		agyRefreshDone: make(chan struct{}),
		deps:          Dependencies{Now: time.Now, AgyModels: func(context.Context) ([]Model, error) { return nil, errors.New("fixture timeout cause") }},
	}
	go service.refreshAgyModels()
	if err := service.WaitForAgyModels(context.Background()); err == nil || !strings.Contains(err.Error(), "fixture timeout cause") {
		t.Fatalf("WaitForAgyModels error=%v", err)
	}
	if got := service.modelsFor("agy"); len(got) == 0 || got[0].ID != "gemini-4-neon-high" {
		t.Fatalf("expected gemini-4-neon-high default fallback, got %#v", got)
	}
}

func TestNewServiceDoesNotBlockOnAgyRefresh(t *testing.T) {
	var called atomic.Bool
	start := time.Now()
	_ = NewService(t.TempDir(), Dependencies{
		Now: time.Now,
		AgyModels: func(ctx context.Context) ([]Model, error) {
			called.Store(true)
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})
	if time.Since(start) > time.Second {
		t.Fatalf("NewService blocked for %v", time.Since(start))
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !called.Load() {
		time.Sleep(time.Millisecond)
	}
	if !called.Load() {
		t.Fatal("NewService did not start background AGY refresh")
	}
}

func TestBuiltInRolesContainAllSixTeamRoles(t *testing.T) {
	roles := BuiltInRoles()
	want := []string{"team-lead", "manager", "developer", "marketer", "reviewer", "tester"}
	if len(roles) != len(want) {
		t.Fatalf("got %d roles: %#v", len(roles), roles)
	}
	for i, id := range want {
		if roles[i].ID != id {
			t.Fatalf("role[%d] = %q, want %q", i, roles[i].ID, id)
		}
	}
}

func TestLoadRolesRejectsCustomArgs(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, RolesFileName)
	if err := os.WriteFile(path, []byte(`[{"id":"custom","name":"Custom","prompt":"hi","args":{"claude":["--model","x"]}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRoles(home); err == nil {
		t.Fatal("custom role args accepted")
	}
}
