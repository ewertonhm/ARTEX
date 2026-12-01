package agent

import (
	"encoding/json"
	"fmt"

	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

const findingIDGuidance = "\n\n**Finding ID conventions**: finding_id is the standalone finding record ID; finding_node_id is the exploration graph node ID. In list_findings / list_task_findings / node_detail / get_task_node_detail, `id` remains the exploration node ID — read the standalone ID from `finding_id` in the same response. get_finding_traffic / bind_finding_traffic use the standalone finding_id. For legacy update_finding_report, the finding_id parameter still takes finding_node_id. Do not use the first line number from report_finding for evidence tools, and do not guess IDs after a numbering error."

// The server supplies the persisted setting. A missing setting/host is off.
// Consulted at assembly and again on writes so an already-running session
// cannot keep binding after the user switches the feature off.
var FindingTrafficBindingEnabled func() bool

func findingTrafficBindingEnabled() bool {
	return FindingTrafficBindingEnabled != nil && FindingTrafficBindingEnabled()
}

// Applied after ToolResolve: user descriptions and prompts remain intact, while
// all actual reporters (including Planner and custom chat agents) see the same
// API contract. Disabled/unbound tools are never reintroduced here.
func findingWorkflowTools(agentKey string, tools []actool.CoreTool) ([]actool.CoreTool, string) {
	if !findingTrafficBindingEnabled() {
		out := make([]actool.CoreTool, 0, len(tools))
		for _, tool := range tools {
			if tool.Name() == "bind_finding_traffic" {
				continue
			}
			if agentKey == "reporter" && (tool.Name() == "traffic_search" || tool.Name() == "traffic_get" || tool.Name() == "traffic_blob") {
				continue
			}
			switch tool.Name() {
			case "report_finding", "add_hint", "add_task_hint":
				// Work on a copy: toggling back on must restore the original schema.
				raw, _ := json.Marshal(tool.InputSchema())
				var schema map[string]any
				if json.Unmarshal(raw, &schema) == nil {
					stripTrafficParameters(schema)
					tool = DecorateTool(tool, tool.Description(), schema)
				}
			}
			out = append(out, tool)
		}
		return out, ""
	}
	out := append([]actool.CoreTool(nil), tools...)
	has := map[string]bool{}
	for i, tool := range out {
		has[tool.Name()] = true
		note := ""
		switch tool.Name() {
		case "report_finding":
			note = "\nBy default the Report Agent verifies and binds traffic before writing the report. The reporter keeps verification commands, key output, and verified real traffic IDs plus their roles in evidence for the Report Agent to cross-check execution logs; no extra packet capture is required for binding. Explicit immediate binding is supported: traffic_refs or evidence_hint_id may submit verified refs; the latter loads structured refs from a task hint. If any ref is invalid the entire report fails. TCP / no-capture cases do not need these optional fields. Returns finding_id (standalone record) and finding_node_id (exploration node)."
		case "add_hint", "add_task_hint":
			note = "\nWhen handing off a confirmed finding, keep verified traffic IDs, roles, notes, and order in traffic_refs on the hint (top-level for one hint, per-element in batch hints), and state in text which finding each ref proves. Do not drop existing traffic refs and send text only. Unverified candidates must not be passed as evidence."
		case "get_finding_traffic", "bind_finding_traffic", "list_findings", "list_task_findings", "node_detail", "get_task_node_detail", "update_finding_report":
			note = findingIDGuidance
		}
		if note != "" {
			out[i] = DecorateTool(tool, tool.Description()+note, tool.InputSchema())
		}
	}
	guidance := ""
	if has["report_finding"] || has["add_task_hint"] || has["add_hint"] {
		guidance = "\n\n**Traffic evidence handoff (optional)**: Auto-binding is done by the Report Agent after the finding is stored and before the report is written. Reporters should keep verification commands, key output, and verified real traffic IDs with roles in evidence, plus intent_id on task runs, so the Report Agent can trace them; do not capture extra packets just to bind. When Auto / Planner reports on behalf of a worker, do not drop refs the worker already had. add_hint / add_task_hint can hand off via traffic_refs; report_finding still accepts traffic_refs / evidence_hint_id for explicit binding. For TCP or no packets, register normally — do not guess IDs or re-probe only to capture traffic."
		if has["add_task_hint"] && !has["add_hint"] {
			guidance += "\nPlatform chat has no task context — do not call report_finding directly; hand off via add_task_hint to the right task and verify with list_task_findings."
		}
		if has["prove_goal"] || has["goal_met"] {
			guidance += "\nBefore marking goals met, finish reporting/handoff for evidence you already have. Do not end the task or cancel workers only because a finding was mentioned in text while handoff is incomplete; missing packets does not require waiting or forced capture."
		}
	}
	if has["update_finding_report"] && has["bind_finding_traffic"] && has["get_finding_traffic"] {
		guidance += "\n\n**Pre-report auto traffic binding (enabled)**: Verify and bind traffic for findings you triggered, then write the report. Get finding_id and finding_node_id from report_finding JSON or get_task_node_detail / list_task_findings. Read finding details, the intent execution trace, and existing evidence; prefer real IDs from the reporter. For HTTP verification with traffic tools, filter with traffic_search and confirm each candidate with traffic_get. Bind in reproduction order via bind_finding_traffic(finding_id, traffic_refs) with baseline / proof / verification / supporting roles. Operate only on this finding — do not recreate findings or re-probe. After binding, call get_finding_traffic again for the latest version and pass that version as evidence_version to update_finding_report (finding_id param still uses finding_node_id). Skip auto-bind for TCP, missing capture, unavailable tools, or no match — write the report from text/command evidence and explain why; never guess traffic to pad evidence. On bind failure, do not claim success; keep existing evidence and note unbound traffic in the report."
	}
	if guidance != "" || has["get_finding_traffic"] || has["update_finding_report"] {
		guidance += findingIDGuidance
	}
	return out, guidance
}

func stripTrafficParameters(schema map[string]any) {
	props, _ := schema["properties"].(map[string]any)
	delete(props, "traffic_refs")
	delete(props, "evidence_hint_id")
	if required, ok := schema["required"].([]any); ok {
		kept := required[:0]
		for _, key := range required {
			if key != "traffic_refs" && key != "evidence_hint_id" {
				kept = append(kept, key)
			}
		}
		schema["required"] = kept
	}
	if hints, ok := props["hints"].(map[string]any); ok {
		if items, ok := hints["items"].(map[string]any); ok {
			stripTrafficParameters(items)
		}
	}
}

// HintTrafficSchema is shared by the task-local and cross-task hint tools.
func HintTrafficSchema() map[string]any {
	return map[string]any{"type": "array", "description": "Optional: verified traffic refs for a specific finding in this hint, in order; report_finding may use evidence_hint_id to load them.", "items": obj(map[string]any{"traffic_id": str("Real traffic ID"), "role": str("baseline / proof / verification / supporting"), "note": str("What conclusion this traffic supports")}, "traffic_id")}
}

func (t *ToolSet) findingRefsFromHint(hintID int64, explicit []db.TrafficRef) ([]db.TrafficRef, error) {
	if hintID <= 0 {
		return db.NormalizeTrafficRefs(explicit)
	}
	n, err := t.ts.GetNode(hintID) // local store only: inherited hints cannot supply evidence
	if err != nil {
		return nil, err
	}
	if n == nil || n.Kind != db.KindHint {
		return nil, fmt.Errorf("evidence_hint_id=%d must be a hint node in this task (inherited hints cannot be used for binding)", hintID)
	}
	var payload struct {
		Refs []db.TrafficRef `json:"traffic_refs"`
	}
	if err := json.Unmarshal(n.Payload, &payload); err != nil {
		return nil, err
	}
	return db.NormalizeTrafficRefs(append(append([]db.TrafficRef{}, explicit...), payload.Refs...))
}