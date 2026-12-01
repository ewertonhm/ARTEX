package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Autumn-27/norma/harness"
)

// runTrace retains the latest tool call so an interrupted run can identify the
// operation that was still in flight.
type runTrace struct {
	startedAt time.Time
	id        string
	name      string
	input     string
	at        time.Time
	pending   bool
}

func (t *runTrace) start(id, name, input string) {
	t.id, t.name, t.input, t.at, t.pending = id, name, input, time.Now(), true
}

func (t *runTrace) done(id string) {
	if id == t.id {
		t.pending = false
	}
}

var reasonHint = map[harness.TerminalReason]string{
	harness.ReasonCompleted:         "Model ended the turn normally but left no text summary; facts and assets follow tool call records.",
	harness.ReasonMaxTurns:          "MaxTurns reached: SDK ran wrap-up and wrote facts/assets; intent marked exhausted for replanning, not failure.",
	harness.ReasonTimeout:           "MaxDuration reached: in-flight tools are interrupted and wrap-up writes facts/assets; intent marked exhausted.",
	harness.ReasonModelError:        "Model/API failure (network, auth, rate limit, upstream 5xx, etc.); intent marked blocked after retries — check get_worker_trace before redispatch.",
	harness.ReasonBlockingLimit:     "Context hit hard limit before the request was sent; narrow intent scope or compress tool output.",
	harness.ReasonPromptTooLong:     "Prompt too long and compaction retries exhausted; cannot continue.",
	harness.ReasonImageError:        "Model does not support multimodal input this turn; use a vision model or avoid image tool output.",
	harness.ReasonStopHookPrevented: "Stop hook prevented ending the turn and continuation failed; check Guard rules.",
	harness.ReasonHookStopped:       "Tool or hook stopped execution (out-of-scope goal or blocked command); see last tool_result.",
	harness.ReasonAbortedStreaming:  "Run cancelled during model streaming",
	harness.ReasonAbortedTools:      "Run cancelled during tool execution",
}

// terminalText renders a terminal event with no final text into a compact summary
// and a Markdown detail block.
func terminalText(ctx context.Context, term *harness.Terminal, tr *runTrace) (string, string) {
	reason := term.Reason
	aborted := reason == harness.ReasonAbortedStreaming || reason == harness.ReasonAbortedTools
	if reason == "" && ctx.Err() != nil {
		aborted = true
	}

	var sum string
	if aborted {
		_, short, _, ok := AbortReason(ctx)
		if !ok {
			short = "Could not resolve cancellation cause"
		}
		stage := "during execution"
		switch reason {
		case harness.ReasonAbortedStreaming:
			stage = "model output"
		case harness.ReasonAbortedTools:
			stage = "tool execution"
		}
		sum = "(run interrupted: " + short + "; stopped in " + stage + progressSuffix(term, tr) + ", not finished)"
	} else if reason == harness.ReasonMaxTurns || reason == harness.ReasonTimeout {
		sum = "(reached run budget (" + string(reason) + "), wrap-up wrote facts" + progressSuffix(term, tr) + "; no text summary)"
	} else {
		hint := terminalReasonHint(reason)
		sum = "(no text summary, terminal " + terminalReasonLabel(reason) + ": " + firstLine(hint, 80) + ")"
	}

	var b strings.Builder
	b.WriteString(sum)
	b.WriteString("\n\n")
	displayReason := terminalReasonLabel(reason)
	fmt.Fprintf(&b, "- **Terminal**: `%s` — %s\n", displayReason, terminalReasonHint(reason))
	if aborted {
		code, _, why, ok := AbortReason(ctx)
		if ok {
			fmt.Fprintf(&b, "- **Cancel cause** (`%s`): %s\n", code, why)
		} else {
			b.WriteString("- **Cancel cause**: unknown; caller may not have used context.WithCancelCause\n")
		}
	}
	if term.Err != nil {
		fmt.Fprintf(&b, "- **Underlying error**: `%v`\n", term.Err)
	}
	if aborted && strings.TrimSpace(term.Text) != "" {
		b.WriteString("- **Partial output before cancel**:\n\n")
		b.WriteString(term.Text)
		b.WriteString("\n\n")
	}
	if term.Turns > 0 {
		fmt.Fprintf(&b, "- **Turns**: %d model turns\n", term.Turns)
	}
	if !tr.startedAt.IsZero() {
		fmt.Fprintf(&b, "- **Run duration**: %s\n", roundDur(time.Since(tr.startedAt)))
	}
	if u := term.Usage; u.InputTokens+u.OutputTokens+u.CacheReadTokens+u.CacheWriteTokens > 0 {
		fmt.Fprintf(&b, "- **Token usage**: in %d / out %d / cache read %d / cache write %d\n",
			u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens)
	}
	if tr.name == "" {
		b.WriteString("- **Tool calls**: run ended before any tool call\n")
	} else if tr.pending {
		fmt.Fprintf(&b, "- **Tool in flight when interrupted**: `%s` (ran %s, **no result**)\n\n  ```json\n  %s\n  ```\n",
			tr.name, roundDur(time.Since(tr.at)), firstLine(tr.input, 300))
	} else {
		fmt.Fprintf(&b, "- **Last tool before interrupt**: `%s` (returned normally)\n", tr.name)
	}
	return sum, b.String()
}

func terminalReasonLabel(reason harness.TerminalReason) string {
	if reason == "" {
		return "context_canceled"
	}
	return string(reason)
}

func terminalReasonHint(reason harness.TerminalReason) string {
	if hint := reasonHint[reason]; hint != "" {
		return hint
	}
	if reason == "" {
		return "Run context was cancelled without a Terminal event"
	}
	return "Unknown terminal reason; harness may have a new TerminalReason — extend reasonHint"
}

func progressSuffix(term *harness.Terminal, tr *runTrace) string {
	var parts []string
	if term.Turns > 0 {
		parts = append(parts, fmt.Sprintf("%d turns", term.Turns))
	}
	if !tr.startedAt.IsZero() {
		parts = append(parts, roundDur(time.Since(tr.startedAt)))
	}
	if len(parts) == 0 {
		return ""
	}
	return ", ran " + strings.Join(parts, " / ")
}

func roundDur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return d.Round(100 * time.Millisecond).String()
	case d < time.Hour:
		return d.Round(time.Second).String()
	default:
		return d.Round(time.Minute).String()
	}
}