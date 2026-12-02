package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/tmp-it-play/zerogravity/internal/acp"
)

// usageStats accumulates per-session token and latency telemetry.
// agy reports inputTokens excluding cache reads, so the prompt size is input+cachedRead.
type usageStats struct {
	Turns       int
	Input       int
	Output      int
	Thought     int
	Cached      int
	ttftSum     time.Duration
	ttftN       int
	elapsedSum  time.Duration
	elapsedN    int
	LastTTFT    time.Duration
	LastElapsed time.Duration
}

func (s *usageStats) Add(u *acp.PromptUsage, ttft, elapsed time.Duration) {
	s.Turns++
	if u != nil {
		s.Input += u.InputTokens
		s.Output += u.OutputTokens
		s.Thought += u.ThoughtTokens
		s.Cached += u.CachedReadTokens
	}
	if ttft > 0 {
		s.ttftSum += ttft
		s.ttftN++
		s.LastTTFT = ttft
	}
	if elapsed > 0 {
		s.elapsedSum += elapsed
		s.elapsedN++
		s.LastElapsed = elapsed
	}
}

// CacheHitRate is cachedRead / (input + cachedRead) in percent; ok=false before any prompt tokens.
func (s usageStats) CacheHitRate() (int, bool) { return cacheRate(s.Input, s.Cached) }

func (s usageStats) AvgTTFT() time.Duration {
	if s.ttftN == 0 {
		return 0
	}
	return s.ttftSum / time.Duration(s.ttftN)
}

func (s usageStats) AvgElapsed() time.Duration {
	if s.elapsedN == 0 {
		return 0
	}
	return s.elapsedSum / time.Duration(s.elapsedN)
}

func (s usageStats) Total() int {
	return s.Input + s.Cached + s.Output + s.Thought
}

func cacheRate(input, cached int) (int, bool) {
	if input+cached <= 0 {
		return 0, false
	}
	return cached * 100 / (input + cached), true
}

func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

// turnFooter renders "end_turn | 1.2s (TTFT 0.4s) | 13.8k tok | cache 84%".
func turnFooter(e *TranscriptEntry) string {
	parts := []string{nonEmpty(e.StopReason, "done")}
	if e.Elapsed > 0 {
		t := formatDuration(e.Elapsed)
		if e.TTFT > 0 {
			t += " (TTFT " + formatDuration(e.TTFT) + ")"
		}
		parts = append(parts, t)
	}
	if e.Tokens > 0 {
		parts = append(parts, formatTokenCount(e.Tokens)+" tok")
	}
	if e.Usage != nil {
		if pct, ok := cacheRate(e.Usage.InputTokens, e.Usage.CachedReadTokens); ok && e.Usage.CachedReadTokens > 0 {
			parts = append(parts, fmt.Sprintf("cache %d%%", pct))
		}
	}
	return strings.Join(parts, " | ")
}

// Context watchdog thresholds on usage_update used/size.
const (
	ctxWarnPct = 60
	ctxCritPct = 80
)

func ctxPercent(used, size int) int {
	if size <= 0 {
		return 0
	}
	return used * 100 / size
}
