package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveContextWindow(t *testing.T) {
	cases := []struct {
		model  string
		used   int64
		size   int64
		basis  string
		approx bool
	}{
		{"claude-sonnet-4-5[1m]", 50_000, 1_000_000, "1m-tag", false},
		{"gemini-4-neon-high", 25_000, 1_000_000, "table", false},
		{"claude-sonnet-4-5", 100_000, 200_000, "table", false},
		{"claude-sonnet-4-5", 250_000, 1_000_000, "overflow", true},
		{"gpt-5-codex", 80_000, 200_000, "table", false},
		{"gpt-5-codex", 500_000, 1_000_000, "overflow", true},
		{"custom-model", 10_000, 200_000, "unknown", true},
		{"custom-model", 300_000, 1_000_000, "overflow", true},
	}
	for _, tc := range cases {
		size, basis, approx := ResolveContextWindow(tc.model, tc.used)
		if size != tc.size || basis != tc.basis || approx != tc.approx {
			t.Errorf("ResolveContextWindow(%q, %d) = (%d, %q, %v), want (%d, %q, %v)",
				tc.model, tc.used, size, basis, approx, tc.size, tc.basis, tc.approx)
		}
	}
}

func TestMeterStatsCacheReadsAntigravityWithLongLine(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "conv", ".system_generated", "logs", "transcript_full.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	bigToolOutput := strings.Repeat("x", 80*1024)
	content := `{"type":"USER_INPUT","created_at":"2026-12-29T18:00:00Z","content":"hi"}` + "\n" +
		`{"type":"GENERIC","created_at":"2026-12-29T18:00:01Z","content":"` + bigToolOutput + `"}` + "\n" +
		`{"type":"PLANNER_RESPONSE","created_at":"2026-12-29T18:00:02Z","model":"gemini-4-neon-high","input_tokens":10000,"cache_read_tokens":5000,"output_tokens":200}` + "\n" +
		`{"type":"PLANNER_RESPONSE","created_at":"2026-12-29T18:01:02Z","model":"gemini-4-neon-high","input_tokens":12000,"cache_read_tokens":8000,"output_tokens":400}` + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var cache MeterStatsCache
	est, ok := cache.Read(path, []string{root}, "antigravity")
	if !ok {
		t.Fatal("expected ok=true for Antigravity transcript")
	}
	if est.Model != "gemini-4-neon-high" || est.ContextTokens != 20_000 || est.WindowSize != 1_000_000 || est.Basis != "table" || est.Approximate {
		t.Fatalf("unexpected estimate: %+v", est)
	}
	if est.LastInput != 20_000 || est.LastOutput != 400 || len(est.RecentSamples) != 2 {
		t.Fatalf("unexpected samples/io: %+v", est)
	}
	if est.RecentSamples[0].Tokens != 15_200 || est.RecentSamples[1].Tokens != 20_400 {
		t.Fatalf("unexpected sample totals: %+v", est.RecentSamples)
	}

	// Second read hits cache cleanly.
	est2, ok2 := cache.Read(path, []string{root}, "antigravity")
	if !ok2 || est2.ContextTokens != 20_000 || len(est2.RecentSamples) != 2 {
		t.Fatalf("cached read mismatch: ok=%v est=%+v", ok2, est2)
	}

	// Path outside allowed roots is rejected.
	if _, ok := cache.Read(path, []string{t.TempDir()}, "antigravity"); ok {
		t.Fatal("expected outside-root path to be rejected")
	}
}

func TestParseClaudeMeterEstimateDeduplicatesMessageIDs(t *testing.T) {
	raw := strings.Join([]string{
		`{"type":"assistant","timestamp":"2026-12-29T18:00:00Z","message":{"id":"m1","model":"claude-sonnet-4-5","usage":{"input_tokens":1000,"cache_creation_input_tokens":2000,"cache_read_input_tokens":500,"output_tokens":50}}}`,
		`{"type":"assistant","timestamp":"2026-12-29T18:00:01Z","message":{"id":"m1","model":"claude-sonnet-4-5","usage":{"input_tokens":1000,"cache_creation_input_tokens":2000,"cache_read_input_tokens":500,"output_tokens":300}}}`,
		`{"type":"assistant","timestamp":"2026-12-29T18:00:05Z","message":{"id":"m2","model":"<synthetic>","usage":{"input_tokens":999,"output_tokens":999}}}`,
	}, "\n")
	est, ok := ParseMeterEstimate(strings.NewReader(raw), "claude", false)
	if !ok {
		t.Fatal("expected ok=true for Claude transcript")
	}
	if est.Model != "claude-sonnet-4-5" || est.ContextTokens != 3500 || est.LastOutput != 300 || est.WindowSize != 200_000 || est.Basis != "table" {
		t.Fatalf("unexpected Claude estimate: %+v", est)
	}
	if len(est.RecentSamples) != 1 || est.RecentSamples[0].Tokens != 3800 {
		t.Fatalf("expected deduplicated sample of 3800, got %+v", est.RecentSamples)
	}
}

func TestParseCodexMeterEstimateUsesExplicitContextWindow(t *testing.T) {
	raw := strings.Join([]string{
		`{"type":"event_msg","timestamp":"2026-12-29T18:00:00Z","payload":{"type":"token_count","info":{"model_context_window":272000,"last_token_usage":{"input_tokens":50000,"cached_input_tokens":40000,"output_tokens":1200}}}}`,
		`{"type":"event_msg","timestamp":"2026-12-29T18:00:10Z","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":52000,"cached_input_tokens":42000,"output_tokens":800}}}}`,
	}, "\n")
	est, ok := ParseMeterEstimate(strings.NewReader(raw), "codex", false)
	if !ok {
		t.Fatal("expected ok=true for Codex transcript")
	}
	if est.ContextTokens != 52_000 || est.LastOutput != 800 || est.WindowSize != 272_000 || est.Basis != "table" || est.Approximate {
		t.Fatalf("unexpected Codex estimate: %+v", est)
	}
	if len(est.RecentSamples) != 2 || est.RecentSamples[1].Tokens != 52_800 {
		t.Fatalf("unexpected Codex samples: %+v", est.RecentSamples)
	}
}
