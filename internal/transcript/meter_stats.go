package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
)

// MeterTailBytes bounds how much of a local transcript tail is scanned for meter
// estimates so large tool outputs inside transcript_full.jsonl do not push
// recent responses out of the window.
const MeterTailBytes = 1024 * 1024

// TokenSample represents the token total for one model response at AtMs.
type TokenSample struct {
	AtMs   int64
	Tokens int64
}

// MeterEstimate holds locally derived context and token-burn metrics parsed
// from a CLI or desktop transcript.
type MeterEstimate struct {
	Model         string
	ContextTokens int64
	WindowSize    int64
	Basis         string // "table" | "1m-tag" | "overflow" | "unknown"
	Approximate   bool
	LastInput     int64
	LastOutput    int64
	RecentSamples []TokenSample
}

// MeterStatsCache caches the latest transcript meter estimate keyed by file
// identity, size, and modification time.
type MeterStatsCache struct {
	mu   sync.Mutex
	path string
	info os.FileInfo
	est  MeterEstimate
	ok   bool
}

// ResolveContextWindow estimates a model's context window size in tokens.
func ResolveContextWindow(model string, used int64) (size int64, basis string, approximate bool) {
	lower := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.Contains(lower, "[1m]"):
		return 1_000_000, "1m-tag", false
	case strings.HasPrefix(lower, "gemini-"):
		return 1_000_000, "table", false
	case strings.HasPrefix(lower, "claude-"):
		if used > 200_000 {
			return 1_000_000, "overflow", true
		}
		return 200_000, "table", false
	case strings.HasPrefix(lower, "gpt-5"), strings.HasPrefix(lower, "o3"), strings.HasPrefix(lower, "o4"):
		if used > 400_000 {
			return 1_000_000, "overflow", true
		}
		return 200_000, "table", false
	default:
		if used > 200_000 {
			return 1_000_000, "overflow", true
		}
		return 200_000, "unknown", true
	}
}

// Read parses meter estimates from the bounded tail of a local transcript under
// allowedRoots. Unchanged files return the cached result without re-reading.
func (c *MeterStatsCache) Read(path string, allowedRoots []string, client string) (MeterEstimate, bool) {
	if c == nil {
		var tmp MeterStatsCache
		return tmp.Read(path, allowedRoots, client)
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if path == "" || !strings.HasSuffix(path, ".jsonl") || !isUnderAnyRoot(path, allowedRoots) {
		return MeterEstimate{}, false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return MeterEstimate{}, false
	}
	if c.info != nil && c.path == path && os.SameFile(c.info, info) &&
		c.info.Size() == info.Size() && c.info.ModTime().Equal(info.ModTime()) {
		return c.est, c.ok
	}

	file, err := os.Open(path)
	if err != nil {
		return MeterEstimate{}, false
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return MeterEstimate{}, false
	}
	info = opened
	truncated := info.Size() > MeterTailBytes
	tail, err := readTail(file, info.Size(), MeterTailBytes)
	if err != nil {
		return MeterEstimate{}, false
	}
	est, ok := ParseMeterEstimate(bytes.NewReader(tail), client, truncated)
	c.path, c.info, c.est, c.ok = path, info, est, ok
	return est, ok
}

// ParseMeterEstimate extracts context usage and per-response token samples from
// a JSONL transcript reader for the specified client format.
func ParseMeterEstimate(r io.Reader, client string, skipFirstLine bool) (MeterEstimate, bool) {
	switch client {
	case "antigravity":
		return parseAgyMeterEstimate(r, skipFirstLine)
	case "codex":
		return parseCodexMeterEstimate(r, skipFirstLine)
	default:
		return parseClaudeMeterEstimate(r, skipFirstLine)
	}
}

func forEachJSONLine(r io.Reader, skipFirstLine bool, fn func([]byte)) {
	reader := bufio.NewReader(r)
	first := true
	for {
		line, err := reader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			if first && skipFirstLine {
				first = false
			} else {
				first = false
				fn(trimmed)
			}
		} else if first {
			first = false
		}
		if err != nil {
			return
		}
	}
}

func parseAgyMeterEstimate(r io.Reader, skipFirstLine bool) (MeterEstimate, bool) {
	var est MeterEstimate
	var found bool
	forEachJSONLine(r, skipFirstLine, func(line []byte) {
		var row struct {
			Type            string `json:"type"`
			Model           string `json:"model"`
			InputTokens     int64  `json:"input_tokens"`
			CacheReadTokens int64  `json:"cache_read_tokens"`
			OutputTokens    int64  `json:"output_tokens"`
			CreatedAt       any    `json:"created_at"`
		}
		if json.Unmarshal(line, &row) != nil || row.Type != "PLANNER_RESPONSE" {
			return
		}
		if row.Model != "" {
			est.Model = clampLine(row.Model, 80)
		}
		ctxTokens := nonNeg(row.InputTokens) + nonNeg(row.CacheReadTokens)
		outTokens := nonNeg(row.OutputTokens)
		if ctxTokens == 0 && outTokens == 0 {
			return
		}
		found = true
		est.ContextTokens = ctxTokens
		est.LastInput = ctxTokens
		est.LastOutput = outTokens
		if at := parseTime(row.CreatedAt); at != nil && *at > 0 {
			est.RecentSamples = append(est.RecentSamples, TokenSample{
				AtMs:   *at,
				Tokens: ctxTokens + outTokens,
			})
		}
	})
	if !found {
		return MeterEstimate{}, false
	}
	est.WindowSize, est.Basis, est.Approximate = ResolveContextWindow(est.Model, est.ContextTokens)
	return est, true
}

func parseClaudeMeterEstimate(r io.Reader, skipFirstLine bool) (MeterEstimate, bool) {
	type sampleEntry struct {
		atMs      int64
		ctxTokens int64
		outTokens int64
	}
	var est MeterEstimate
	var found bool
	var samples []sampleEntry
	idToIdx := make(map[string]int)

	forEachJSONLine(r, skipFirstLine, func(line []byte) {
		var row struct {
			Type      string `json:"type"`
			Timestamp any    `json:"timestamp"`
			Message   struct {
				ID    string      `json:"id"`
				Model string      `json:"model"`
				Usage claudeUsage `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &row) != nil || row.Type != "assistant" || row.Message.Model == "<synthetic>" {
			return
		}
		if row.Message.Model != "" {
			est.Model = clampLine(row.Message.Model, 80)
		}
		ctxPtr := tokenSum(row.Message.Usage.Input, row.Message.Usage.CacheCreation, row.Message.Usage.CacheRead)
		outPtr := tokenSum(row.Message.Usage.Output)
		var ctxTokens, outTokens int64
		if ctxPtr != nil {
			ctxTokens = *ctxPtr
		}
		if outPtr != nil {
			outTokens = *outPtr
		}
		if ctxTokens == 0 && outTokens == 0 {
			return
		}
		found = true
		est.ContextTokens = ctxTokens
		est.LastInput = ctxTokens
		est.LastOutput = outTokens
		var atMs int64
		if at := parseTime(row.Timestamp); at != nil && *at > 0 {
			atMs = *at
		}
		entry := sampleEntry{atMs: atMs, ctxTokens: ctxTokens, outTokens: outTokens}
		if row.Message.ID != "" {
			if idx, ok := idToIdx[row.Message.ID]; ok {
				samples[idx] = entry
				return
			}
			idToIdx[row.Message.ID] = len(samples)
		}
		samples = append(samples, entry)
	})
	if !found {
		return MeterEstimate{}, false
	}
	for _, s := range samples {
		if s.atMs > 0 && s.ctxTokens+s.outTokens > 0 {
			est.RecentSamples = append(est.RecentSamples, TokenSample{
				AtMs:   s.atMs,
				Tokens: s.ctxTokens + s.outTokens,
			})
		}
	}
	est.WindowSize, est.Basis, est.Approximate = ResolveContextWindow(est.Model, est.ContextTokens)
	return est, true
}

func parseCodexMeterEstimate(r io.Reader, skipFirstLine bool) (MeterEstimate, bool) {
	var est MeterEstimate
	var found bool
	var explicitWindow int64
	forEachJSONLine(r, skipFirstLine, func(line []byte) {
		var row struct {
			Type      string `json:"type"`
			Timestamp any    `json:"timestamp"`
			Payload   struct {
				Type string `json:"type"`
				Info struct {
					ModelContextWindow int64 `json:"model_context_window"`
					LastTokenUsage     struct {
						InputTokens       int64 `json:"input_tokens"`
						CachedInputTokens int64 `json:"cached_input_tokens"`
						OutputTokens      int64 `json:"output_tokens"`
					} `json:"last_token_usage"`
				} `json:"info"`
			} `json:"payload"`
		}
		if json.Unmarshal(line, &row) != nil || row.Type != "event_msg" || row.Payload.Type != "token_count" {
			return
		}
		if row.Payload.Info.ModelContextWindow > 0 {
			explicitWindow = row.Payload.Info.ModelContextWindow
		}
		u := row.Payload.Info.LastTokenUsage
		ctxTokens := nonNeg(u.InputTokens)
		if ctxTokens == 0 {
			ctxTokens = nonNeg(u.CachedInputTokens)
		}
		outTokens := nonNeg(u.OutputTokens)
		if ctxTokens == 0 && outTokens == 0 {
			return
		}
		found = true
		est.ContextTokens = ctxTokens
		est.LastInput = ctxTokens
		est.LastOutput = outTokens
		if at := parseTime(row.Timestamp); at != nil && *at > 0 {
			est.RecentSamples = append(est.RecentSamples, TokenSample{
				AtMs:   *at,
				Tokens: ctxTokens + outTokens,
			})
		}
	})
	if !found {
		return MeterEstimate{}, false
	}
	if explicitWindow > 0 {
		est.WindowSize = explicitWindow
		est.Basis = "table"
		est.Approximate = false
	} else {
		est.WindowSize, est.Basis, est.Approximate = ResolveContextWindow(est.Model, est.ContextTokens)
	}
	return est, true
}

func nonNeg(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}
