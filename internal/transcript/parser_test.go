package transcript

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func parseOne(t *testing.T, line string) []Item {
	t.Helper()
	return NewParser().Line([]byte(line))
}

func TestLine(t *testing.T) {
	tests := []struct {
		name  string
		line  string
		kinds []Kind
		check func(t *testing.T, items []Item)
	}{
		{
			name:  "typed prompt",
			line:  `{"type":"user","uuid":"u1","promptSource":"typed","origin":{"kind":"human"},"message":{"role":"user","content":"Fix the bug"}}`,
			kinds: []Kind{KindUser},
			check: func(t *testing.T, it []Item) {
				if it[0].Text != "Fix the bug" || it[0].Meta["source"] != "typed" {
					t.Fatalf("%+v", it[0])
				}
			},
		},
		{
			name:  "agent-manager preamble is split off",
			line:  `{"type":"user","uuid":"u2","message":{"content":"This session is already named. You can rename it later with agent-manager rename \"<name>\" only if the user asks. Do not rename it now. Then do the task:\n\nShip it."}}`,
			kinds: []Kind{KindUser},
			check: func(t *testing.T, it []Item) {
				if it[0].Text != "Ship it." || !strings.HasSuffix(it[0].Preamble, "Then do the task:") {
					t.Fatalf("text %q preamble %q", it[0].Text, it[0].Preamble)
				}
			},
		},
		{
			name:  "deferred rename directive",
			line:  `{"type":"user","uuid":"u3","message":{"content":"Run this exact shell command once: agent-manager rename \"<name>\". Run rename only this once. Then continue."}}`,
			kinds: []Kind{KindNotice},
			check: labelIs("agent-manager"),
		},
		{
			name:  "slash command",
			line:  `{"type":"user","uuid":"u4","message":{"content":"<command-message>review</command-message>\n<command-name>/review</command-name>\n<command-args>PR 12</command-args>"}}`,
			kinds: []Kind{KindNotice},
			check: func(t *testing.T, it []Item) {
				if it[0].Label != "command" || it[0].Text != "/review PR 12" {
					t.Fatalf("%+v", it[0])
				}
			},
		},
		{
			name:  "command output with ANSI",
			line:  `{"type":"user","uuid":"u5","message":{"content":"<local-command-stdout>\u001b[1mDone\u001b[0m</local-command-stdout>"}}`,
			kinds: []Kind{KindNotice},
			check: func(t *testing.T, it []Item) {
				if it[0].Label != "command-output" || it[0].Text != "Done" {
					t.Fatalf("%+v", it[0])
				}
			},
		},
		{
			name:  "task notification by origin",
			line:  `{"type":"user","uuid":"u6","origin":{"kind":"task-notification"},"message":{"content":"<task-notification>done</task-notification>"}}`,
			kinds: []Kind{KindNotice},
			check: labelIs("task-notification"),
		},
		{
			name:  "peer message",
			line:  `{"type":"user","uuid":"u7","isMeta":true,"origin":{"kind":"peer"},"message":{"content":"From api-session: ready"}}`,
			kinds: []Kind{KindPeer},
		},
		{
			name:  "subagent report delivered as a peer message",
			line:  `{"type":"user","uuid":"u7b","origin":{"kind":"peer","from":"a1","senderTaskId":"a1","name":"code-reviewer","handback":true,"handbackReportText":"  Found two issues.\n","body":"[Subagent hand-back] preamble"},"message":{"content":"Another Claude session sent a message:\n<agent-message from=\"a1\">\n[Subagent hand-back] preamble\n  Found two issues.\n</agent-message>"}}`,
			kinds: []Kind{KindPeer},
			check: func(t *testing.T, items []Item) {
				it := items[0]
				if it.Label != "handback" || it.Text != "Found two issues." || it.Meta["agent"] != "code-reviewer" || it.Meta["taskId"] != "a1" {
					t.Fatalf("handback item = %+v", it)
				}
			},
		},
		{
			name:  "peer message keeps its body without the wrapper",
			line:  `{"type":"user","uuid":"u7c","origin":{"kind":"peer","from":"s2","body":"Build is green."},"message":{"content":"Another Claude session sent a message:\n<agent-message from=\"s2\">\nBuild is green.\n</agent-message>"}}`,
			kinds: []Kind{KindPeer},
			check: func(t *testing.T, items []Item) {
				if items[0].Label != "" || items[0].Text != "Build is green." {
					t.Fatalf("peer item = %+v", items[0])
				}
			},
		},
		{
			name:  "system reminder",
			line:  `{"type":"user","uuid":"u8","isMeta":true,"message":{"content":"<system-reminder>be brief</system-reminder>"}}`,
			kinds: []Kind{KindNotice},
			check: labelIs("system-reminder"),
		},
		{
			name:  "other meta text",
			line:  `{"type":"user","uuid":"u9","isMeta":true,"message":{"content":"Caveat text"}}`,
			kinds: []Kind{KindNotice},
			check: labelIs("injected"),
		},
		{
			name:  "interrupt marker",
			line:  `{"type":"user","uuid":"u10","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`,
			kinds: []Kind{KindNotice},
			check: labelIs("interrupted"),
		},
		{
			name:  "compact summary",
			line:  `{"type":"user","uuid":"u11","isCompactSummary":true,"message":{"content":"Summary of earlier work"}}`,
			kinds: []Kind{KindCompactSummary},
		},
		{
			name:  "tool result with structured edit detail",
			line:  `{"type":"user","uuid":"u12","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"}]},"toolUseResult":{"filePath":"/a.go","originalFile":"WHOLE FILE","structuredPatch":[{"oldStart":1,"lines":["-a","+b"]}]}}`,
			kinds: []Kind{KindToolResult},
			check: func(t *testing.T, it []Item) {
				r := it[0].Result
				if r.ToolUseID != "toolu_1" || r.Content != "ok" {
					t.Fatalf("%+v", r)
				}
				d := string(r.Detail)
				if strings.Contains(d, "WHOLE FILE") || !strings.Contains(d, "structuredPatch") {
					t.Fatalf("detail %s", d)
				}
			},
		},
		{
			name:  "tool result content blocks and error",
			line:  `{"type":"user","uuid":"u13","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_2","is_error":true,"content":[{"type":"text","text":"line one"},{"type":"image","source":{"media_type":"image/png"}}]}]}}`,
			kinds: []Kind{KindToolResult},
			check: func(t *testing.T, it []Item) {
				if r := it[0].Result; !r.IsError || r.Content != "line one\n[image]" {
					t.Fatalf("%+v", r)
				}
			},
		},
		{
			name:  "pasted image",
			line:  `{"type":"user","uuid":"u14","message":{"content":[{"type":"text","text":"see this"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AAAA"}}]}}`,
			kinds: []Kind{KindUser, KindImage},
		},
		{
			name:  "assistant blocks share the message id",
			line:  `{"type":"assistant","uuid":"a1","thinkingDurationMs":1200,"message":{"id":"msg_1","content":[{"type":"thinking","thinking":"","signature":"x"},{"type":"text","text":"Hi"},{"type":"tool_use","id":"toolu_3","name":"Bash","input":{"command":"ls"}}]}}`,
			kinds: []Kind{KindThinking, KindText, KindToolUse},
			check: func(t *testing.T, it []Item) {
				for _, i := range it {
					if i.MessageID != "msg_1" {
						t.Fatalf("message id %q", i.MessageID)
					}
				}
				if it[0].Meta["durationMs"] != 1200.0 || it[2].Tool.Name != "Bash" || string(it[2].Tool.Input) != `{"command":"ls"}` {
					t.Fatalf("%+v %+v", it[0], it[2].Tool)
				}
			},
		},
		{
			name:  "unknown assistant block keeps its siblings",
			line:  `{"type":"assistant","uuid":"a2","message":{"id":"msg_2","content":[{"type":"quantum","v":1},{"type":"text","text":"after"}]}}`,
			kinds: []Kind{KindRaw, KindText},
		},
		{
			name:  "turn duration",
			line:  `{"type":"system","uuid":"s1","subtype":"turn_duration","durationMs":3200}`,
			kinds: []Kind{KindSystem},
			check: func(t *testing.T, it []Item) {
				if it[0].Label != "turn_duration" || it[0].Meta["durationMs"] != 3200.0 {
					t.Fatalf("%+v", it[0])
				}
			},
		},
		{
			name:  "compact boundary",
			line:  `{"type":"system","uuid":"s2","subtype":"compact_boundary","content":"Conversation compacted"}`,
			kinds: []Kind{KindCompact},
		},
		{
			name:  "queued human prompt",
			line:  `{"type":"attachment","uuid":"t1","attachment":{"type":"queued_command","prompt":[{"type":"text","text":"also do X"}],"origin":{"kind":"human"}}}`,
			kinds: []Kind{KindUser},
			check: func(t *testing.T, it []Item) {
				if it[0].Text != "also do X" || it[0].Meta["queued"] != true {
					t.Fatalf("%+v", it[0])
				}
			},
		},
		{
			name:  "queued task notification",
			line:  `{"type":"attachment","uuid":"t2","attachment":{"type":"queued_command","prompt":"<task-notification>x</task-notification>","origin":{"kind":"task-notification"}}}`,
			kinds: []Kind{KindNotice},
			check: labelIs("task-notification"),
		},
		{
			name:  "other attachment",
			line:  `{"type":"attachment","uuid":"t3","attachment":{"type":"environment","cwd":"/x"}}`,
			kinds: []Kind{KindAttachment},
			check: labelIs("environment"),
		},
		{
			name:  "pr link meta",
			line:  `{"type":"pr-link","sessionId":"s","prNumber":12,"prUrl":"https://example.test/pr/12","prRepository":"o/r"}`,
			kinds: []Kind{KindMeta},
			check: func(t *testing.T, it []Item) {
				if it[0].Label != "pr-link" || it[0].Meta["prNumber"] != 12.0 {
					t.Fatalf("%+v", it[0])
				}
			},
		},
		{
			name:  "reminder inside a prompt is split out",
			line:  `{"type":"user","uuid":"r1","message":{"content":"Please check this\n<system-reminder>internal note</system-reminder>"}}`,
			kinds: []Kind{KindUser, KindNotice},
			check: func(t *testing.T, it []Item) {
				if it[0].Text != "Please check this" || it[1].Text != "internal note" {
					t.Fatalf("%q %q", it[0].Text, it[1].Text)
				}
			},
		},
		{
			name:  "shell escape input",
			line:  `{"type":"user","uuid":"b1","message":{"content":"<bash-input>git status</bash-input>"}}`,
			kinds: []Kind{KindNotice},
			check: labelIs("bash-input"),
		},
		{
			name:  "shell input keeps the command without the space after !",
			line:  `{"type":"user","uuid":"b2","message":{"content":"<bash-input> ls -la</bash-input>"}}`,
			kinds: []Kind{KindNotice},
			check: func(t *testing.T, it []Item) {
				if it[0].Label != "bash-input" || it[0].Text != "ls -la" {
					t.Fatalf("%q %q", it[0].Label, it[0].Text)
				}
			},
		},
		{
			name:  "shell output on stdout",
			line:  `{"type":"user","uuid":"b3","message":{"content":"<bash-stdout>bang-out</bash-stdout><bash-stderr></bash-stderr>"}}`,
			kinds: []Kind{KindNotice},
			check: func(t *testing.T, it []Item) {
				if it[0].Label != "bash-output" || it[0].Text != "bang-out" || it[0].Meta != nil {
					t.Fatalf("%q %q %v", it[0].Label, it[0].Text, it[0].Meta)
				}
			},
		},
		{
			name:  "shell output only on stderr is a failure",
			line:  `{"type":"user","uuid":"b4","message":{"content":"<bash-stdout></bash-stdout><bash-stderr>line1\nls: /nope: No such file or directory\n</bash-stderr>"}}`,
			kinds: []Kind{KindNotice},
			check: func(t *testing.T, it []Item) {
				if it[0].Text != "line1\nls: /nope: No such file or directory" || it[0].Meta["stderr"] != true {
					t.Fatalf("%q %v", it[0].Text, it[0].Meta)
				}
			},
		},
		{
			name:  "shell output on both streams",
			line:  `{"type":"user","uuid":"b5","message":{"content":"<bash-stdout>out</bash-stdout><bash-stderr>warn</bash-stderr>"}}`,
			kinds: []Kind{KindNotice},
			check: func(t *testing.T, it []Item) {
				if it[0].Text != "out\nwarn" || it[0].Meta != nil {
					t.Fatalf("%q %v", it[0].Text, it[0].Meta)
				}
			},
		},
		{
			name:  "shell output with nothing",
			line:  `{"type":"user","uuid":"b6","message":{"content":"<bash-stdout></bash-stdout><bash-stderr></bash-stderr>"}}`,
			kinds: []Kind{KindNotice},
			check: func(t *testing.T, it []Item) {
				if it[0].Label != "bash-output" || it[0].Text != "" {
					t.Fatalf("%q %q", it[0].Label, it[0].Text)
				}
			},
		},
		{
			name:  "no-content placeholder is dropped",
			line:  `{"type":"assistant","uuid":"nc","message":{"id":"m9","content":[{"type":"text","text":"(no content)"}]}}`,
			kinds: nil,
		},
		{
			name:  "usage lands once, on the last block",
			line:  `{"type":"assistant","uuid":"us1","message":{"id":"mu","model":"claude-x","usage":{"input_tokens":10,"cache_read_input_tokens":1000,"cache_creation_input_tokens":200,"output_tokens":55},"content":[{"type":"text","text":"a"},{"type":"tool_use","id":"t","name":"Bash","input":{}}]}}`,
			kinds: []Kind{KindText, KindToolUse},
			check: func(t *testing.T, it []Item) {
				if it[0].Meta != nil {
					t.Fatalf("usage on first block: %+v", it[0].Meta)
				}
				u, _ := it[1].Meta["usage"].(map[string]any)
				if u["contextTokens"] != 1210.0 || u["outputTokens"] != 55.0 || u["model"] != "claude-x" {
					t.Fatalf("usage %+v", u)
				}
			},
		},
		{
			name:  "compaction size and trigger",
			line:  `{"type":"system","uuid":"cb1","subtype":"compact_boundary","content":"Conversation compacted","compactMetadata":{"preTokens":967064,"trigger":"auto"}}`,
			kinds: []Kind{KindCompact},
			check: func(t *testing.T, it []Item) {
				if it[0].Meta["preTokens"] != 967064.0 || it[0].Meta["trigger"] != "auto" {
					t.Fatalf("meta %+v", it[0].Meta)
				}
			},
		},
		{
			name:  "cost state",
			line:  `{"type":"cost-state","sessionId":"s","totalCostUSD":1.5,"totalLinesAdded":10,"totalLinesRemoved":2,"totalDuration":60000,"modelUsage":{"m":{"inputTokens":5}}}`,
			kinds: []Kind{KindMeta},
			check: func(t *testing.T, it []Item) {
				if it[0].Label != "cost-state" || it[0].Meta["totalCostUSD"] != 1.5 || it[0].Meta["modelUsage"] == nil {
					t.Fatalf("%+v", it[0])
				}
			},
		},
		{"skipped bookkeeping", `{"type":"api-request-blob","hash":"h","message":{}}`, nil, nil},
		{"malformed json", `{"type":"user",`, []Kind{KindRaw}, notBookkeeping},
		{"json array", `[1,2,3]`, []Kind{KindRaw}, nil},
		{"no type", `{"uuid":"x","message":{}}`, []Kind{KindRaw}, nil},
		{"unknown type", `{"type":"hologram","uuid":"h1"}`, []Kind{KindRaw}, notBookkeeping},
		// An unknown record with no uuid and no message is bookkeeping:
		// still a raw item, flagged so the view gathers it.
		{"unknown bookkeeping", `{"type":"brand-new-marker","sessionId":"s","toolUseId":"t1"}`, []Kind{KindRaw}, func(t *testing.T, it []Item) {
			if it[0].Meta["bookkeeping"] != true || it[0].Label != "unknown record type brand-new-marker" || it[0].Raw == "" {
				t.Fatalf("%+v", it[0])
			}
		}},
		{"unknown with a null message", `{"type":"brand-new-marker","message":null}`, []Kind{KindRaw}, func(t *testing.T, it []Item) {
			if it[0].Meta["bookkeeping"] != true {
				t.Fatalf("%+v", it[0])
			}
		}},
		{"unknown with a message", `{"type":"brand-new-turn","message":{"content":"words"}}`, []Kind{KindRaw}, notBookkeeping},
		{"wrong-typed content", `{"type":"user","uuid":"w1","message":{"content":12345}}`, []Kind{KindRaw}, nil},
		{"wrong-typed message", `{"type":"assistant","uuid":"w2","message":"text"}`, []Kind{KindRaw}, nil},
		{"wrong-typed field", `{"type":"user","uuid":7}`, []Kind{KindRaw}, nil},
		{"blank line", `   `, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items := parseOne(t, tt.line)
			var kinds []Kind
			for _, it := range items {
				kinds = append(kinds, it.Kind)
			}
			if strings.Join(kindStrings(kinds), ",") != strings.Join(kindStrings(tt.kinds), ",") {
				t.Fatalf("kinds = %v, want %v (%+v)", kinds, tt.kinds, items)
			}
			if tt.check != nil {
				tt.check(t, items)
			}
		})
	}
}

func labelIs(want string) func(t *testing.T, it []Item) {
	return func(t *testing.T, it []Item) {
		t.Helper()
		if it[0].Label != want {
			t.Fatalf("label = %q, want %q", it[0].Label, want)
		}
	}
}

func kindStrings(ks []Kind) []string {
	out := make([]string, len(ks))
	for i, k := range ks {
		out[i] = string(k)
	}
	return out
}

func TestDuplicatesAndSequence(t *testing.T) {
	p := NewParser()
	line := []byte(`{"type":"user","uuid":"same","message":{"content":"hi"}}`)
	first := p.Line(line)
	second := p.Line(line)
	third := p.Line([]byte(`{"type":"assistant","uuid":"next","message":{"id":"m","content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}}`))
	if len(first) != 1 || len(second) != 0 || p.Stats().Duplicates != 1 {
		t.Fatalf("duplicate handling: %v %v %+v", first, second, p.Stats())
	}
	if first[0].Seq != 0 || third[0].Seq != 1 || third[1].Seq != 2 {
		t.Fatalf("sequence: %d %d %d", first[0].Seq, third[0].Seq, third[1].Seq)
	}
}

func TestClone(t *testing.T) {
	p := NewParser()
	p.Line([]byte(`{"type":"user","uuid":"u1","message":{"content":"hi"}}`))
	p.Line([]byte(`{"type":"api-request"}`))
	c := p.Clone()
	// The clone remembers what the original saw.
	if got := c.Line([]byte(`{"type":"user","uuid":"u1","message":{"content":"hi"}}`)); len(got) != 0 {
		t.Fatalf("clone forgot a seen uuid: %v", got)
	}
	// And what it sees afterwards does not reach the original.
	c.Line([]byte(`{"type":"user","uuid":"u2","message":{"content":"new"}}`))
	c.Line([]byte(`{"type":"api-request"}`))
	if got := p.Line([]byte(`{"type":"user","uuid":"u2","message":{"content":"new"}}`)); len(got) != 1 || got[0].Seq != 1 {
		t.Fatalf("original saw the clone's uuid: %v", got)
	}
	if p.Stats().Skipped["api-request"] != 1 || c.Stats().Skipped["api-request"] != 2 {
		t.Fatalf("skipped counts shared: %v %v", p.Stats().Skipped, c.Stats().Skipped)
	}
}

func TestSessionOwnerIsBookkeeping(t *testing.T) {
	p := NewParser()
	// Made-up ids: the record carries account and organization identifiers.
	got := p.Line([]byte(`{"type":"session-owner","accountUuid":"00000000-0000-4000-8000-000000000001","organizationUuid":"00000000-0000-4000-8000-000000000002","sessionId":"00000000-0000-4000-8000-000000000003"}`))
	if len(got) != 0 {
		t.Fatalf("session-owner produced items: %v", got)
	}
	st := p.Stats()
	if st.Skipped["session-owner"] != 1 || st.Raw != 0 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestPastedContentIsUnwrapped(t *testing.T) {
	tests := []struct {
		name   string
		text   string
		want   string
		pasted bool
	}{
		{"alone", "\n\n<pasted_content id=\"ab12\">\n1. Yes\n2. No\n3. Later\n</pasted_content id=\"ab12\">\n", "1. Yes\n2. No\n3. Later", true},
		{"after typed words", "Use these:\n\n<pasted_content id=\"ab12\">\none\ntwo\n</pasted_content id=\"ab12\">\n", "Use these:\n\none\ntwo", true},
		{"two pastes", "<pasted_content id=\"a1\">\nfirst\n</pasted_content id=\"a1\">\nand\n<pasted_content id=\"b2\">\nsecond\n</pasted_content id=\"b2\">\n", "first\nand\nsecond", true},
		{"unclosed stays as written", "<pasted_content id=\"a1\">\nno end", "<pasted_content id=\"a1\">\nno end", false},
		{"plain prompt untouched", "  keep my spacing\n", "  keep my spacing\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			line, _ := json.Marshal(map[string]any{"type": "user", "uuid": "u-" + tt.name, "promptSource": "typed", "message": map[string]any{"content": tt.text}})
			got := NewParser().Line(line)
			if len(got) != 1 || got[0].Kind != KindUser || got[0].Text != tt.want {
				t.Fatalf("items = %+v, want one user item with text %q", got, tt.want)
			}
			if pasted, _ := got[0].Meta["pasted"].(bool); pasted != tt.pasted || got[0].Meta["source"] != "typed" {
				t.Fatalf("meta = %v, want pasted=%v and source typed", got[0].Meta, tt.pasted)
			}
		})
	}
}

func TestAssistantEffortIsOnUsage(t *testing.T) {
	line := `{"type":"assistant","uuid":"a1","effort":"high","message":{"id":"m1","model":"claude-opus-5-5","content":[{"type":"text","text":"Done."}],"usage":{"input_tokens":10,"cache_read_input_tokens":5,"output_tokens":3}}}`
	items := NewParser().Line([]byte(line))
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	u, _ := items[0].Meta["usage"].(map[string]any)
	if u["model"] != "claude-opus-5-5" || u["effort"] != "high" {
		t.Fatalf("usage = %v", u)
	}
	// Records from versions that do not write it carry no effort.
	items = NewParser().Line([]byte(strings.Replace(line, `"effort":"high",`, "", 1)))
	if u, _ := items[0].Meta["usage"].(map[string]any); u["model"] != "claude-opus-5-5" || u["effort"] != nil {
		t.Fatalf("usage without effort = %v", u)
	}
}

func TestVersionStutterIsDeduped(t *testing.T) {
	p := NewParser()
	a := p.Line([]byte(`{"type":"assistant","uuid":"x1","message":{"id":"msg_s","content":[{"type":"text","text":"hello"}]}}`))
	b := p.Line([]byte(`{"type":"assistant","uuid":"x2","message":{"id":"msg_s","content":[{"type":"text","text":"hello"}]}}`))
	c := p.Line([]byte(`{"type":"assistant","uuid":"x3","message":{"id":"msg_s","content":[{"type":"tool_use","id":"t","name":"Bash","input":{}}]}}`))
	if len(a) != 1 || len(b) != 0 || len(c) != 1 {
		t.Fatalf("got %d %d %d items, want 1 0 1", len(a), len(b), len(c))
	}
}

func TestLargeOutputIsCapped(t *testing.T) {
	big := strings.Repeat("x", maxContent+100)
	line, _ := json.Marshal(map[string]any{
		"type": "user", "uuid": "big",
		"message":       map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": "t", "content": big}}},
		"toolUseResult": map[string]any{"stdout": big},
	})
	it := parseOne(t, string(line))
	r := it[0].Result
	if !r.Truncated || len(r.Content) != maxContent || len(r.Detail) > maxContent+200 {
		t.Fatalf("truncated=%v content=%d detail=%d", r.Truncated, len(r.Content), len(r.Detail))
	}
}

// notBookkeeping checks a raw item stays in the conversation.
func notBookkeeping(t *testing.T, it []Item) {
	t.Helper()
	if it[0].Meta["bookkeeping"] != nil {
		t.Fatalf("flagged as bookkeeping: %+v", it[0])
	}
}

func TestStripANSI(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain", "plain"},
		{"\x1b[31mred\x1b[0m", "red"},
		{"\x1b]8;;https://x\x07link\x1b]8;;\x07", "link"},
		{"\x1b[?25lhidden cursor\x1b[?25h", "hidden cursor"},
	}
	for _, tt := range tests {
		if got := StripANSI(tt.in); got != tt.want {
			t.Errorf("StripANSI(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// TestSamples parses every anonymized real transcript. Real samples must
// produce no raw items: a raw item there means a record shape the parser
// should learn. The hand-written edge cases must parse without panicking.
func TestSamples(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "transcripts", "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no samples: %v", err)
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			p := NewParser()
			var items []Item
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 1<<20), 64<<20)
			for sc.Scan() {
				items = append(items, p.Line(sc.Bytes())...)
			}
			if err := sc.Err(); err != nil {
				t.Fatal(err)
			}
			st := p.Stats()
			counts := map[Kind]int{}
			for _, it := range items {
				counts[it.Kind]++
			}
			t.Logf("lines=%d items=%d raw=%d dup=%d skipped=%v kinds=%v", st.Lines, st.Items, st.Raw, st.Duplicates, st.Skipped, counts)
			if filepath.Base(path) == "edge-cases.jsonl" {
				if st.Raw < 6 || counts[KindUser] != 1 || st.Duplicates != 1 {
					t.Fatalf("edge cases: raw=%d users=%d dup=%d", st.Raw, counts[KindUser], st.Duplicates)
				}
				return
			}
			for _, it := range items {
				if it.Kind == KindRaw {
					t.Errorf("raw item: %s: %.200s", it.Label, it.Raw)
				}
			}
			if filepath.Base(path) == "bash-edit-diff.jsonl" {
				// The viewer shows the files a shell command changed from
				// bashEditDiff, so the slimmed detail must keep it.
				var detail struct {
					BashEditDiff struct {
						Files []struct {
							FilePath string            `json:"filePath"`
							Hunks    []json.RawMessage `json:"hunks"`
						} `json:"files"`
					} `json:"bashEditDiff"`
				}
				for _, it := range items {
					if it.Kind == KindToolResult && it.Result != nil {
						_ = json.Unmarshal(it.Result.Detail, &detail)
					}
				}
				if n := len(detail.BashEditDiff.Files); n != 3 || len(detail.BashEditDiff.Files[0].Hunks) == 0 {
					t.Fatalf("bashEditDiff files = %d, want 3 with hunks", n)
				}
				return
			}
			if filepath.Base(path) == "mid-turn-message.jsonl" {
				// The user's own words, without Claude Code's wrapper.
				it := items[0]
				if it.Kind != KindUser || it.Meta["source"] != "mid-turn" || strings.Contains(it.Text, "while you were working") || strings.Contains(it.Text, "This is how") || it.Text == "" {
					t.Fatalf("mid-turn = %s %v %q", it.Kind, it.Meta, it.Text)
				}
				return
			}
			if filepath.Base(path) == "pasted-content.jsonl" {
				// The pasted words as typed, without Claude Code's tags.
				it := items[0]
				if it.Kind != KindUser || it.Meta["pasted"] != true || strings.Contains(it.Text, "pasted_content") || !strings.HasPrefix(it.Text, "1. ") || strings.HasSuffix(it.Text, "\n") {
					t.Fatalf("pasted = %s %v %q", it.Kind, it.Meta, it.Text)
				}
				return
			}
			if filepath.Base(path) == "api-request-route.jsonl" {
				// Request bookkeeping: counted, never shown.
				if len(items) != 0 {
					t.Fatalf("api-request-route items = %+v", items)
				}
				return
			}
			if filepath.Base(path) == "fork-context-ref.jsonl" {
				// The fork's own reply shows; the reference is counted.
				if len(items) != 1 || counts[KindText] != 1 || p.Stats().Skipped["fork-context-ref"] != 1 {
					t.Fatalf("fork-context-ref = %v skipped %v", counts, p.Stats().Skipped)
				}
				return
			}
			if filepath.Base(path) == "call-started.jsonl" {
				// The tool call shows once, from the assistant record.
				if len(items) != 2 || counts[KindToolUse] != 1 || counts[KindToolResult] != 1 || p.Stats().Skipped["call-started"] != 1 {
					t.Fatalf("call-started = %v skipped %v", counts, p.Stats().Skipped)
				}
				return
			}
			if filepath.Base(path) == "bash-mode.jsonl" {
				// Shell lines and replies, no typed prompt; see
				// TestBashModeSample.
				if counts[KindNotice] != 4 || counts[KindText] == 0 {
					t.Fatalf("bash mode = %v", counts)
				}
				return
			}
			if filepath.Base(path) == "peer-handback.jsonl" {
				// A subagent's report: the clean report text, its agent
				// and task id, not the delivery wrapper.
				it := items[0]
				if it.Kind != KindPeer || it.Label != "handback" || it.Meta["agent"] == nil || it.Meta["taskId"] == nil || strings.Contains(it.Text, "<agent-message") || strings.HasPrefix(it.Text, "[") {
					t.Fatalf("handback = %s %q %v %.80q", it.Kind, it.Label, it.Meta, it.Text)
				}
				return
			}
			if counts[KindUser] == 0 || counts[KindText] == 0 {
				t.Fatalf("no conversation parsed: %v", counts)
			}
		})
	}
}

// A message with nothing to show is counted, and a null content is raw.
func TestEmptyMessagesAreCounted(t *testing.T) {
	p := NewParser()
	lines := []string{
		`{"type":"user","uuid":"e1","message":{"content":[]}}`,
		`{"type":"assistant","uuid":"e2","message":{"id":"m","content":[{"type":"text","text":"(no content)"}]}}`,
	}
	for _, l := range lines {
		if items := p.Line([]byte(l)); len(items) != 0 {
			t.Fatalf("%s: items = %+v", l, items)
		}
	}
	if st := p.Stats(); st.Skipped["empty user"] != 1 || st.Skipped["empty assistant"] != 1 {
		t.Fatalf("skipped = %v", st.Skipped)
	}
	for _, l := range []string{
		`{"type":"user","uuid":"n1","message":{"content":null}}`,
		`{"type":"assistant","uuid":"n2","message":{"id":"m2"}}`,
	} {
		items := p.Line([]byte(l))
		if len(items) != 1 || items[0].Kind != KindRaw {
			t.Fatalf("%s: items = %+v", l, items)
		}
	}
}

func TestUnfinished(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		line string
		mod  time.Time
		want bool
	}{
		{"being written", `{"type":"user","mess`, now.Add(-time.Second), true},
		{"complete without a newline", `{"type":"user"}`, now.Add(-time.Second), false},
		{"ended with a newline", "{\"type\":\n", now.Add(-time.Second), false},
		{"left unfinished long ago", `{"type":"user","mess`, now.Add(-time.Hour), false},
	}
	for _, tt := range tests {
		if got := Unfinished([]byte(tt.line), tt.mod, now); got != tt.want {
			t.Errorf("%s: got %v", tt.name, got)
		}
	}
}

// /color writes the session's prompt bar color (Claude Code 2.1.332); it is
// metadata, not an unrecognized event.
func TestAgentColorIsMetadata(t *testing.T) {
	items := NewParser().Line([]byte(`{"type":"agent-color","agentColor":"cyan","sessionId":"0b1c2d3e-0000-4000-8000-0000000000c0"}`))
	if len(items) != 1 || items[0].Kind == KindRaw {
		t.Fatalf("items = %+v", items)
	}
}

// TestBashModeSample reads bash mode records written by Claude Code
// 2.1.332: "! cmd" is recorded with the space after the "!", and a failing
// command's output arrives on stderr with stdout empty.
func TestBashModeSample(t *testing.T) {
	data, err := os.ReadFile("../../testdata/transcripts/bash-mode.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	p := NewParser()
	var notices []Item
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		for _, it := range p.Line([]byte(line)) {
			if it.Kind == KindRaw {
				t.Fatalf("raw item %q", it.Raw)
			}
			if it.Kind == KindNotice {
				notices = append(notices, it)
			}
		}
	}
	if len(notices) != 4 {
		t.Fatalf("notices %+v", notices)
	}
	for _, n := range notices {
		if strings.Contains(n.Text, "<bash-") || strings.Contains(n.Text, "</bash-") {
			t.Fatalf("tags left in %q", n.Text)
		}
	}
	in, out := notices[2], notices[3]
	if in.Label != "bash-input" || strings.HasPrefix(in.Text, " ") {
		t.Fatalf("input %q %q", in.Label, in.Text)
	}
	if out.Label != "bash-output" || out.Meta["stderr"] != true || out.Text == "" {
		t.Fatalf("output %q %q %v", out.Label, out.Text, out.Meta)
	}
	if notices[1].Meta != nil {
		t.Fatalf("stdout output marked as an error: %v", notices[1].Meta)
	}
}
