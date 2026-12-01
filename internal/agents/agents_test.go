package agents

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gsperry/agent-desk/internal/transcript"
)

func parse(t *testing.T, lines ...string) []transcript.Item {
	t.Helper()
	p := transcript.NewParser()
	var items []transcript.Item
	for _, l := range lines {
		items = append(items, p.Line([]byte(l))...)
	}
	return items
}

func call(id string, background bool) string {
	bg := "false"
	if background {
		bg = "true"
	}
	return `{"type":"assistant","uuid":"u-` + id + `","message":{"id":"m-` + id + `","content":[{"type":"tool_use","id":"` + id + `","name":"Agent","input":{"description":"d","run_in_background":` + bg + `}}]}}`
}

func result(id string, async, isErr bool) string {
	detail := `{}`
	if async {
		detail = `{"isAsync":true,"agentId":"x"}`
	}
	e := "false"
	if isErr {
		e = "true"
	}
	return `{"type":"user","uuid":"r-` + id + `","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","is_error":` + e + `,"content":"ok"}]},"toolUseResult":` + detail + `}`
}

func notification(id, status string) string {
	return `{"type":"user","uuid":"n-` + id + `","origin":{"kind":"task-notification"},"message":{"content":"<task-notification>\n<task-id>a</task-id>\n<tool-use-id>` + id + `</tool-use-id>\n<status>` + status + `</status>\n<summary>s</summary>\n</task-notification>"}}`
}

func TestStatuses(t *testing.T) {
	items := parse(t,
		call("bg-done", true), result("bg-done", true, false), notification("bg-done", "completed"),
		call("bg-failed", true), result("bg-failed", true, false), notification("bg-failed", "failed"),
		call("bg-running", true), result("bg-running", true, false),
		call("fg-done", false), result("fg-done", false, false),
		call("fg-error", false), result("fg-error", false, true),
		call("bg-killed", true), result("bg-killed", true, false), notification("bg-killed", "killed"),
	)
	got := Statuses(items)
	want := map[string]string{"bg-done": StatusCompleted, "bg-failed": StatusFailed, "fg-done": StatusCompleted, "fg-error": StatusFailed, "bg-killed": StatusStopped}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if _, ok := got["bg-running"]; ok {
		t.Errorf("bg-running has a status: %q", got["bg-running"])
	}
}

// taskNote is a notification naming the subagent by task id, with the
// tool call id it carries (a resumed subagent's differs from its first).
func taskNote(task, toolUse, status, summary string) string {
	body := `<task-notification>\n<task-id>` + task + `</task-id>\n`
	if toolUse != "" {
		body += `<tool-use-id>` + toolUse + `</tool-use-id>\n`
	}
	if status != "" {
		body += `<status>` + status + `</status>\n`
	}
	body += `<summary>` + summary + `</summary>\n</task-notification>`
	return `{"type":"user","uuid":"n-` + task + toolUse + status + `","origin":{"kind":"task-notification"},"message":{"content":"` + body + `"}}`
}

// send is the parent's SendMessage to an agent, and Claude Code's answer.
func send(id, to, answer string, isError bool) []string {
	e := "false"
	if isError {
		e = "true"
	}
	return []string{
		`{"type":"assistant","uuid":"s-` + id + `","message":{"id":"m-` + id + `","content":[{"type":"tool_use","id":"` + id + `","name":"SendMessage","input":{"to":"` + to + `","message":"more"}}]}}`,
		`{"type":"user","uuid":"sr-` + id + `","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","is_error":` + e + `,"content":` + strconv.Quote(answer) + `}]}}`,
	}
}

func TestStatusesFollowResumes(t *testing.T) {
	toolUse := map[string]string{"agentA": "callA"}
	resumed := `{"success":true,"message":"Resuming agent agentA","resumedAgentId":"agentA"}`
	queued := `{"success":true,"message":"Message queued for delivery to agentA at its next tool round"}`
	finished := taskNote("agentA", "callA", "completed", "Agent finished")
	tests := []struct {
		name  string
		lines []string
		want  string
	}{
		{"finished", []string{call("callA", true), result("callA", true, false), finished}, StatusCompleted},
		{"resumed by the parent's SendMessage", append([]string{call("callA", true), result("callA", true, false), finished}, send("s1", "agentA", resumed, false)...), StatusRunning},
		{"finished again, notified by task id with another tool call id", append(append([]string{call("callA", true), result("callA", true, false), finished}, send("s1", "agentA", resumed, false)...), taskNote("agentA", "toolu_other", "completed", "Agent finished")), StatusCompleted},
		{"finished again, notified by task id alone", append(append([]string{call("callA", true), result("callA", true, false), finished}, send("s1", "agentA", resumed, false)...), taskNote("agentA", "", "completed", "Agent finished")), StatusCompleted},
		{"woken by the user from its view", []string{call("callA", true), result("callA", true, false), finished, taskNote("agentA", "", "", `Agent \"x\" was resumed by the user`)}, StatusRunning},
		{"a message queued to a running agent changes nothing", append([]string{call("callA", true), result("callA", true, false)}, send("s1", "agentA", queued, false)...), ""},
		{"a failed SendMessage does not resume it", append([]string{call("callA", true), result("callA", true, false), finished}, send("s1", "agentA", resumed, true)...), StatusCompleted},
		{"a SendMessage to another agent does not resume it", append([]string{call("callA", true), result("callA", true, false), finished}, send("s1", "agentB", strings.ReplaceAll(resumed, "agentA", "agentB"), false)...), StatusCompleted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := statusesOf(parse(t, tt.lines...), toolUse)["callA"]
			if got != tt.want {
				t.Errorf("status = %q, want %q", got, tt.want)
			}
		})
	}
}

// stamped adds a timestamp to a record.
func stamped(line, at string) string {
	return strings.Replace(line, `{"type":`, `{"timestamp":"`+at+`","type":`, 1)
}

// stop is the parent's TaskStop on a task, and Claude Code's answer.
func stop(id, task, answer string, isError bool) []string {
	e := "false"
	if isError {
		e = "true"
	}
	return []string{
		`{"type":"assistant","uuid":"t-` + id + `","message":{"id":"m-` + id + `","content":[{"type":"tool_use","id":"` + id + `","name":"TaskStop","input":{"task_id":"` + task + `"}}]}}`,
		`{"type":"user","uuid":"tr-` + id + `","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","is_error":` + e + `,"content":` + strconv.Quote(answer) + `}]}}`,
	}
}

func TestStatusesInTimeOrder(t *testing.T) {
	toolUse := map[string]string{"agentA": "callA"}
	resumed := taskNote("agentA", "", "", `Agent \"x\" was resumed by the user`)
	completed := taskNote("agentA", "", "completed", "Agent is waiting on its own background work")
	stopped := `{"message":"Successfully stopped task: agentA (x)","task_id":"agentA","task_type":"local_agent"}`
	base := []string{call("callA", true), result("callA", true, false)}
	cat := func(parts ...[]string) []string {
		var out []string
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	tests := []struct {
		name  string
		lines []string
		want  string
	}{
		// Claude Code wrote the resume, the completion, then a copy of the
		// earlier resume: the copy does not undo the completion.
		{"a late copy of an earlier resume", cat(base, []string{
			stamped(resumed, "2026-11-16T00:26:35.000Z"),
			stamped(completed, "2026-11-16T00:26:50.000Z"),
			stamped(resumed, "2026-11-16T00:26:35.000Z"),
		}), StatusCompleted},
		{"a resume after the completion still counts", cat(base, []string{
			stamped(completed, "2026-11-16T00:26:50.000Z"),
			stamped(resumed, "2026-11-16T00:30:00.000Z"),
		}), StatusRunning},
		{"stopped by the parent's TaskStop", cat(base, []string{stamped(completed, "2026-11-16T00:26:50.000Z")}, stop("t1", "agentA", stopped, false)), StatusStopped},
		{"a TaskStop that failed", cat(base, []string{stamped(completed, "2026-11-16T00:26:50.000Z")}, stop("t1", "agentA", "No task found", true)), StatusCompleted},
		{"a TaskStop on a shell", cat(base, stop("t1", "bash-42", `{"message":"Successfully stopped task: bash-42"}`, false)), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := statusesOf(parse(t, tt.lines...), toolUse)["callA"]; got != tt.want {
				t.Errorf("status = %q, want %q", got, tt.want)
			}
		})
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestListAndTranscript(t *testing.T) {
	conv := filepath.Join(t.TempDir(), "projects", "p", "conv-1.jsonl")
	write(t, conv, "")
	dir := Dir(conv)
	write(t, filepath.Join(dir, "agent-aaa.meta.json"), `{"agentType":"executor","description":"Build it","toolUseId":"bg-done","spawnDepth":1,"pickedEffortModel":"opus"}`)
	write(t, filepath.Join(dir, "agent-aaa.jsonl"), `{"type":"user","uuid":"s1","timestamp":"2026-11-10T10:00:00Z","isSidechain":true,"message":{"content":"Build it"}}`+"\n"+`{"type":"assistant","uuid":"s2","timestamp":"2026-11-10T10:01:00Z","message":{"id":"x","content":[{"type":"text","text":"Built."}]}}`+"\n")
	write(t, filepath.Join(dir, "agent-bbb.meta.json"), `{"agentType":"auditor","description":"Audit it","toolUseId":"bg-running","spawnDepth":1}`)
	write(t, filepath.Join(dir, "agent-bbb.jsonl"), `{"type":"user","uuid":"t1","timestamp":"2026-11-10T11:00:00Z","message":{"content":"Audit it"}}`+"\n")
	write(t, filepath.Join(dir, "agent-..evil.meta.json"), `{}`)
	write(t, filepath.Join(dir, "agent-ccc.meta.json"), `not json`)

	parent := parse(t, call("bg-done", true), result("bg-done", true, false), notification("bg-done", "completed"), call("bg-running", true), result("bg-running", true, false))
	agents, err := List(conv, parent)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range agents {
		got = append(got, a.ID+"/"+a.Type+"/"+a.Status+"/"+a.Started)
	}
	want := "bbb/auditor/running/2026-11-10T11:00:00Z,aaa/executor/completed/2026-11-10T10:00:00Z"
	if strings.Join(got, ",") != want {
		t.Fatalf("agents = %v\nwant %s", got, want)
	}
	if agents[1].Model != "opus" || agents[1].Description != "Build it" || agents[1].LastActivity == "" {
		t.Fatalf("agent detail %+v", agents[1])
	}

	items, err := Transcript(conv, "aaa")
	if err != nil || len(items) != 2 || items[1].Text != "Built." {
		t.Fatalf("transcript %+v, %v", items, err)
	}
	for _, id := range []string{"zzz", "../../etc/passwd", ""} {
		if _, err := Transcript(conv, id); err != ErrNotFound {
			t.Errorf("Transcript(%q) err = %v", id, err)
		}
	}
	none, err := List(filepath.Join(t.TempDir(), "other.jsonl"), nil)
	if err != nil || len(none) != 0 {
		t.Fatalf("no subagents: %v %v", none, err)
	}
}

func TestActive(t *testing.T) {
	conv := filepath.Join(t.TempDir(), "c1.jsonl")
	dir := Dir(conv)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for name, age := range map[string]time.Duration{
		"agent-a.jsonl":     10 * time.Second,
		"agent-b.jsonl":     80 * time.Second,
		"agent-c.jsonl":     5 * time.Minute,
		"agent-a.meta.json": time.Second,
		"notes.jsonl":       time.Second,
	} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	if got := Active(conv, 90*time.Second, now); got != 2 {
		t.Errorf("Active = %d, want 2", got)
	}
	if got := Active(filepath.Join(t.TempDir(), "none.jsonl"), time.Minute, now); got != 0 {
		t.Errorf("no subagents = %d", got)
	}
}

// A subagent another subagent started reports to that subagent's
// transcript, not the main one; and a meta that says finished is not left
// running. The meta files are in the shape Claude Code 2.1.332 writes
// (parentAgentId, finished), with made-up values.
func TestNestedSubagents(t *testing.T) {
	conv := filepath.Join(t.TempDir(), "projects", "p", "conv-2.jsonl")
	write(t, conv, "")
	dir := Dir(conv)
	line := func(uuid string) string {
		return `{"type":"user","uuid":"` + uuid + `","timestamp":"2026-11-30T10:00:00Z","isSidechain":true,"message":{"content":"go"}}` + "\n"
	}
	// lead was started by the main agent and started three of its own.
	write(t, filepath.Join(dir, "agent-lead.meta.json"), `{"agentType":"general-purpose","description":"Lead","toolUseId":"main-call","spawnDepth":1,"finished":true}`)
	write(t, filepath.Join(dir, "agent-lead.jsonl"), line("l0")+strings.Join([]string{
		call("n-done", true), result("n-done", true, false), notification("n-done", "completed"),
		call("n-failed", true), result("n-failed", true, false), notification("n-failed", "failed"),
		call("n-open", true), result("n-open", true, false),
	}, "\n")+"\n")
	for _, n := range []struct{ id, call, finished string }{
		{"done", "n-done", `,"finished":true`},
		{"failed", "n-failed", `,"finished":true`},
		{"open", "n-open", ``},
		{"quiet", "n-quiet", `,"finished":true`},
	} {
		write(t, filepath.Join(dir, "agent-"+n.id+".meta.json"), `{"agentType":"Explore","description":"`+n.id+`","toolUseId":"`+n.call+`","spawnDepth":2,"parentAgentId":"lead","isFork":false`+n.finished+`}`)
		write(t, filepath.Join(dir, "agent-"+n.id+".jsonl"), line("s-"+n.id))
	}
	// The main transcript knows only the lead's call, and has no outcome for
	// it; its meta says finished.
	agents, err := List(conv, parse(t, call("main-call", true), result("main-call", true, false)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, a := range agents {
		got[a.ID] = a.Status
	}
	want := map[string]string{"lead": StatusCompleted, "done": StatusCompleted, "failed": StatusFailed, "open": StatusRunning, "quiet": StatusCompleted}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: %q, want %q", id, got[id], w)
		}
	}
	// A notification the lead receives later is picked up.
	f, err := os.OpenFile(filepath.Join(dir, "agent-lead.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(notification("n-open", "completed") + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	later := time.Now().Add(time.Second)
	_ = os.Chtimes(filepath.Join(dir, "agent-lead.jsonl"), later, later)
	agents, err = List(conv, parse(t, call("main-call", true), result("main-call", true, false)))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range agents {
		if a.ID == "open" && a.Status != StatusCompleted {
			t.Fatalf("open after its notification: %q", a.Status)
		}
	}
}
