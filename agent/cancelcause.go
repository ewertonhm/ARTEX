package agent

import (
	"context"
	"errors"
	"fmt"
)

// AbortCause names why an agent run's context was cancelled. Every cancellation
// site should attach one so the activity trace can report the real initiator.
type AbortCause struct {
	Code  string
	Short string
	Text  string
}

func (c *AbortCause) Error() string { return c.Text }

func cause(code, short, text string) *AbortCause {
	return &AbortCause{Code: code, Short: short, Text: text}
}

// Causef builds a cause that includes runtime-specific detail.
func Causef(code, short, format string, args ...any) *AbortCause {
	return &AbortCause{Code: code, Short: short, Text: fmt.Sprintf(format, args...)}
}

var (
	// Task-level execution context.
	AbortPausedByUser = cause("paused_by_user", "User paused the task",
		"The user paused the task via POST /api/tasks/{id}/control (action=pause). This Planner/Worker run was cancelled; running intents return to frontier (open) and will be reclaimed from scratch after resume.")
	AbortPausedByOrchestrator = cause("paused_by_orchestrator", "Orchestrator agent paused the task",
		"The orchestrator agent called pause_task on this task. This Planner/Worker run was cancelled; running intents return to frontier (open) and restart after resume.")
	AbortTaskDeleted = cause("task_deleted", "Task was deleted",
		"The task is being deleted (DELETE /api/tasks/{id}); the deletion barrier cancelled running Planner, Worker, and main Agent — this run's results will not be used.")
	AbortPausedOnReload = cause("paused_on_reload", "Backend restored paused task state",
		"On startup the backend restored paused state from the database. This run was cancelled; normally no Agent is running during restore.")
	AbortGoalMet = cause("goal_met", "Planner judged task goals met",
		"The planner judged goals met and set the task to done, then cancelled still-running Workers; those intents are marked stopped, not failed.")
	AbortSettleDrainTimeout = cause("settle_drain_timeout", "Task timeout settle drain exhausted",
		"After task timeout the engine waited for Workers to settle, but the 90s drain window was insufficient, so a hard cancel ran; intents are marked exhausted and facts/assets from settle are kept.")

	// Per-work context.
	AbortKilledByPlanner = cause("killed_by_planner", "Planner terminated this intent",
		"The planner called kill_work on this intent (off-track or no longer worthwhile). The intent is marked stopped and will not be reclaimed automatically.")
	AbortWorkPausedByUser = cause("work_paused_by_user", "User paused this Worker intent",
		"The user paused the running Worker. This call was cancelled and the intent is paused; intents, facts, findings, and activity are kept — resume restarts from scratch.")
	AbortWorkCancelledByUser = cause("work_cancelled_by_user", "User deleted this Worker intent",
		"The user deleted the running Worker. This call was cancelled; after the Worker exits writes, the server soft- or hard-deletes the intent per user choice.")
	AbortWorkFinished = cause("work_finished", "Worker finished normally",
		"The Worker finished normally; the engine released its context in detachWork. This is not an interrupt; if it appears in an interrupt message, cancel raced with teardown.")
	AbortPausedRaceGuard = cause("paused_race_guard", "Refuse new runs while task is paused",
		"While the task is paused the engine refuses new execution contexts to prevent claim/pause races; claimed intents return to frontier.")

	// Main Agent and standalone conversation contexts.
	AbortChatStoppedByUser = cause("chat_stopped_by_user", "User stopped this chat turn",
		"The user clicked Stop and aborted this main or session Agent turn. Activity is kept; you may send another message.")
	AbortChatPausedWithTask = cause("chat_paused_with_task", "Task pause aborted main Agent chat",
		"Pausing the task also cancelled the running main Agent chat. Activity is kept; resuming the task does not replay this turn.")
	AbortChatTurnFinished = cause("chat_turn_finished", "Chat turn finished and released context",
		"This chat turn ended normally and the server is releasing its context. Not an interrupt; if shown as one, cancel raced with teardown.")

	// Process-level and per-run hard backstop.
	AbortShutdown = cause("shutdown", "Backend process is shutting down",
		"The backend received SIGINT/SIGTERM (restart, upgrade, or shutdown). All Agents are cancelled; leftover running intents reset to open after restart.")
	AbortRunHardTimeout = cause("run_hard_timeout", "Per-run hard timeout backstop fired",
		"The run exceeded soft wall-clock budget plus grace — likely a stuck model request or tool — so normal turn-boundary settle could not run. Check the last tool call that never returned.")
)

// AbortReason resolves the named cause attached to a cancelled run context.
func AbortReason(ctx context.Context) (code, short, text string, ok bool) {
	c := context.Cause(ctx)
	if c == nil {
		return "", "", "", false
	}
	var ac *AbortCause
	if errors.As(c, &ac) {
		return ac.Code, ac.Short, ac.Text, true
	}
	switch {
	case errors.Is(c, context.DeadlineExceeded):
		return "deadline_exceeded", "Parent context deadline exceeded",
			"Parent context hit its deadline without WithTimeoutCause: " + c.Error(), true
	case errors.Is(c, context.Canceled):
		return "canceled_no_cause", "Canceller did not attach a named cause",
			"Context was cancelled without context.WithCancelCause; register a cause in agent/cancelcause.go at the cancel site", true
	default:
		return "other", firstLine(c.Error(), 80), c.Error(), true
	}
}