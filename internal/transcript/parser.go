package transcript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const (
	maxContent = 64 << 10
	maxRaw     = 16 << 10

	labelTaskNotification = "task-notification"
)

// skipped records are bookkeeping with no reading value. They are counted in
// Stats rather than emitted; request payload copies alone can be most of a file.
var skipped = map[string]bool{
	"api-request": true, "api-request-blob": true, "api-request-shape": true,
	"queue-operation": true, "file-history-snapshot": true, "file-history-delta": true,
	"atis-latch": true, "tools-used": true, "last-prompt": true,
	// session-owner names the account and organization a session belongs to,
	// written when a session is moved to another machine. No reading value.
	"session-owner": true,
	// api-request-route names the provider and credential type a request
	// went to (Claude Code 2.1.337).
	"api-request-route": true,
	// call-started repeats a tool_use block of the assistant record written
	// alongside it: same id, name and input (Claude Code 2.1.351).
	"call-started": true,
	// fork-context-ref opens a forked subagent's transcript: the parent
	// session, its last record and how many records the fork inherited
	// (Claude Code 2.1.325).
	"fork-context-ref": true,
}

// metaFields maps metadata record types to the fields the header reads.
var metaFields = map[string][]string{
	"ai-title":        {"aiTitle"},
	"custom-title":    {"customTitle"},
	"agent-name":      {"agentName"},
	"agent-color":     {"agentColor"},
	"mode":            {"mode"},
	"permission-mode": {"permissionMode"},
	"pr-link":         {"prNumber", "prUrl", "prRepository"},
	"continued-in":    {"continuedInSessionId"},
	"agent-setting":   {"agentSetting"},
	"cost-state": {"totalCostUSD", "totalDuration", "totalAPIDuration", "totalToolDuration",
		"totalLinesAdded", "totalLinesRemoved", "modelUsage", "hasUnknownModelCost"},
}

// Parser turns lines into items. It keeps state across lines (sequence
// numbers, duplicate detection), so use one Parser per transcript file.
type Parser struct {
	stats Stats
	seq   int
	seen  map[string]bool
	// seenContent catches assistant records Claude Code rewrites with a new
	// uuid but the same message id and content, as after a version upgrade.
	seenContent map[string]bool
}

func NewParser() *Parser {
	return &Parser{seen: map[string]bool{}, seenContent: map[string]bool{}, stats: Stats{Skipped: map[string]int{}}}
}

func (p *Parser) Stats() Stats { return p.stats }

// Clone copies a parser, so a reader can carry on from its state without
// changing the original.
func (p *Parser) Clone() *Parser {
	c := &Parser{stats: p.stats, seq: p.seq, seen: make(map[string]bool, len(p.seen)), seenContent: make(map[string]bool, len(p.seenContent))}
	c.stats.Skipped = make(map[string]int, len(p.stats.Skipped))
	for k, v := range p.stats.Skipped {
		c.stats.Skipped[k] = v
	}
	for k := range p.seen {
		c.seen[k] = true
	}
	for k := range p.seenContent {
		c.seenContent[k] = true
	}
	return c
}

type record struct {
	Type             string          `json:"type"`
	Subtype          string          `json:"subtype"`
	UUID             string          `json:"uuid"`
	Timestamp        string          `json:"timestamp"`
	IsSidechain      bool            `json:"isSidechain"`
	IsMeta           bool            `json:"isMeta"`
	IsCompactSummary bool            `json:"isCompactSummary"`
	PromptSource     string          `json:"promptSource"`
	Origin           json.RawMessage `json:"origin"`
	Message          json.RawMessage `json:"message"`
	ToolUseResult    json.RawMessage `json:"toolUseResult"`
	Content          json.RawMessage `json:"content"`
	Attachment       json.RawMessage `json:"attachment"`
	Level            string          `json:"level"`
	Error            json.RawMessage `json:"error"`
	DurationMs       *float64        `json:"durationMs"`
	CompactMetadata  *struct {
		PreTokens *float64 `json:"preTokens"`
		Trigger   string   `json:"trigger"`
	} `json:"compactMetadata"`
	ThinkingMs *float64 `json:"thinkingDurationMs"`
	// Effort is the effort level the turn ran at, on assistant records.
	Effort string `json:"effort"`
}

type message struct {
	ID      string          `json:"id"`
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"`
	Usage   *usage          `json:"usage"`
}

type usage struct {
	Input         float64 `json:"input_tokens"`
	CacheRead     float64 `json:"cache_read_input_tokens"`
	CacheCreation float64 `json:"cache_creation_input_tokens"`
	Output        float64 `json:"output_tokens"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
	Source    struct {
		MediaType string `json:"media_type"`
	} `json:"source"`
}

// Line parses one JSONL line into zero or more items.
func (p *Parser) Line(line []byte) []Item {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil
	}
	p.stats.Lines++
	var r record
	if err := json.Unmarshal(line, &r); err != nil {
		return p.emit(rawItem(line, "malformed: "+shortErr(err)))
	}
	if r.Type == "" {
		return p.emit(rawItem(line, "record without a type"))
	}
	if skipped[r.Type] {
		p.stats.Skipped[r.Type]++
		return nil
	}
	if r.UUID != "" {
		if p.seen[r.UUID] {
			p.stats.Duplicates++
			return nil
		}
		p.seen[r.UUID] = true
	}
	base := Item{UUID: r.UUID, Time: r.Timestamp, Sidechain: r.IsSidechain}
	var items []Item
	switch {
	case r.Type == "user":
		items = p.user(base, r, line)
	case r.Type == "assistant":
		items = p.assistant(base, r, line)
	case r.Type == "system":
		items = []Item{system(base, r)}
	case r.Type == "attachment":
		items = []Item{attachment(base, r, line)}
	case metaFields[r.Type] != nil:
		items = []Item{meta(base, r.Type, line)}
	default:
		it := withBase(base, rawItem(line, "unknown record type "+r.Type))
		if bookkeeping(r) {
			it.Meta = map[string]any{"bookkeeping": true}
		}
		items = []Item{it}
	}
	if len(items) == 0 {
		// A message with no content to show, such as an empty block list
		// or only a streaming placeholder, is counted, never dropped
		// unseen.
		p.stats.Skipped["empty "+r.Type]++
	}
	return p.emit(items...)
}

func (p *Parser) emit(items ...Item) []Item {
	for i := range items {
		items[i].Seq = p.seq
		p.seq++
		p.stats.Items++
		if items[i].Kind == KindRaw {
			p.stats.Raw++
		}
	}
	return items
}

// bookkeeping reports an unknown record shaped like Claude Code's
// bookkeeping: no uuid and no message, as with request routes, call
// markers and fork references. It stays a raw item, kept and counted, and
// the view gathers such items in one place instead of showing each in the
// conversation. An unknown record with a message or a uuid is part of the
// conversation and shows where it falls.
func bookkeeping(r record) bool {
	return r.UUID == "" && (len(r.Message) == 0 || string(r.Message) == "null")
}

func withBase(base Item, it Item) Item {
	it.UUID, it.Time, it.Sidechain = base.UUID, base.Time, base.Sidechain
	return it
}

func rawItem(line []byte, reason string) Item {
	raw := string(line)
	if len(raw) > maxRaw {
		raw = raw[:maxRaw] + "…"
	}
	return Item{Kind: KindRaw, Label: reason, Raw: raw}
}

func shortErr(err error) string {
	s := err.Error()
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

func decodeMessage(raw json.RawMessage) (message, bool) {
	var m message
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil {
		return m, false
	}
	return m, true
}

// contentBlocks reads message content, which is either a string or a list
// of blocks.
func contentBlocks(raw json.RawMessage) (text string, blocks []json.RawMessage, ok bool) {
	// A missing or null content is not an empty message; it is shown raw.
	if t := bytes.TrimSpace(raw); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return "", nil, false
	}
	if json.Unmarshal(raw, &text) == nil {
		return text, nil, true
	}
	if json.Unmarshal(raw, &blocks) == nil {
		return "", blocks, true
	}
	return "", nil, false
}

func (p *Parser) user(base Item, r record, line []byte) []Item {
	m, ok := decodeMessage(r.Message)
	if !ok {
		return []Item{withBase(base, rawItem(line, "user record without a message"))}
	}
	text, blocks, ok := contentBlocks(m.Content)
	if !ok {
		return []Item{withBase(base, rawItem(line, "user content is neither text nor blocks"))}
	}
	if blocks == nil {
		return p.userText(base, r, text)
	}
	var items []Item
	for _, braw := range blocks {
		var b block
		if json.Unmarshal(braw, &b) != nil {
			items = append(items, withBase(base, rawItem(braw, "malformed content block")))
			continue
		}
		switch b.Type {
		case "text":
			items = append(items, p.userText(base, r, b.Text)...)
		case "tool_result":
			it := base
			it.Kind = KindToolResult
			it.Result = toolResult(b, r.ToolUseResult)
			items = append(items, it)
		case "image":
			it := base
			it.Kind = KindImage
			it.Label = b.Source.MediaType
			items = append(items, it)
		default:
			items = append(items, withBase(base, rawItem(braw, "unknown user block "+b.Type)))
		}
	}
	return items
}

// midTurn is Claude Code's wrapper around a message the user sent while
// the agent was working.
var midTurn = regexp.MustCompile(`(?s)^The user sent a new message while you were working:\n(.*?)(?:\n\nThis is how Claude Code surfaces messages the user sends mid-turn.*)?$`)

var (
	preamblePattern = regexp.MustCompile(`(?s)\A(.*?agent-manager rename "<name>".*?Then do the task:)\s*(.*)\z`)
	deferredPattern = regexp.MustCompile(`(?s)\A.*agent-manager rename "<name>".*Then continue\.\s*\z`)
	commandName     = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
	commandArgs     = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
	tagged          = regexp.MustCompile(`(?s)\A\s*<([a-z][a-z0-9_-]*)>(.*?)(?:</[a-z][a-z0-9_-]*>)?\s*\z`)
	reminder        = regexp.MustCompile(`(?s)<system-reminder>(.*?)</system-reminder>`)
	// pastedContent is how Claude Code records a multi-line paste in a
	// prompt: the pasted text between tags that repeat an id. Go has no
	// back-references, so the closing tag is matched on its shape alone.
	pastedContent = regexp.MustCompile(`(?s)<pasted_content id="[^"]*">\n?(.*?)\n?</pasted_content id="[^"]*">`)
)

// userText classifies one piece of user text. Reminders embedded in a
// human prompt are split out so the prompt reads as written.
func (p *Parser) userText(base Item, r record, text string) []Item {
	it := p.classifyUserText(base, r, text)
	if it.Kind != KindUser || !strings.Contains(text, "<system-reminder>") {
		return []Item{it}
	}
	var items []Item
	for _, m := range reminder.FindAllStringSubmatch(it.Text, -1) {
		n := base
		n.Kind, n.Label, n.Text = KindNotice, "system-reminder", strings.TrimSpace(m[1])
		items = append(items, n)
	}
	it.Text = strings.TrimSpace(reminder.ReplaceAllString(it.Text, ""))
	if it.Text == "" && it.Preamble == "" {
		return items
	}
	return append([]Item{it}, items...)
}

// peerItem reads a message Claude Code delivered from another session. A
// background subagent's report arrives this way (origin.handback), with
// the report alone in handbackReportText and the subagent's type in name;
// it becomes a peer item labelled "handback". Other peer messages keep
// their body without the delivery wrapper.
func peerItem(it Item, raw json.RawMessage, text string) Item {
	var o struct {
		Name     string `json:"name"`
		From     string `json:"from"`
		TaskID   string `json:"senderTaskId"`
		Body     string `json:"body"`
		Handback bool   `json:"handback"`
		Report   string `json:"handbackReportText"`
	}
	_ = json.Unmarshal(raw, &o)
	it.Kind, it.Text = KindPeer, text
	meta := map[string]any{}
	if o.Name != "" {
		meta["agent"] = o.Name
	}
	if o.TaskID != "" {
		meta["taskId"] = o.TaskID
	} else if o.From != "" {
		meta["taskId"] = o.From
	}
	switch {
	case o.Handback && strings.TrimSpace(o.Report) != "":
		it.Label, it.Text = "handback", strings.TrimSpace(o.Report)
	case strings.TrimSpace(o.Body) != "":
		it.Text = strings.TrimSpace(o.Body)
	}
	if len(meta) > 0 {
		it.Meta = meta
	}
	return it
}

func originKind(raw json.RawMessage) string {
	var o struct {
		Kind string `json:"kind"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &o) == nil {
		return o.Kind
	}
	return ""
}

var (
	bashStdout = regexp.MustCompile(`(?s)<bash-stdout>(.*?)</bash-stdout>`)
	bashStderr = regexp.MustCompile(`(?s)<bash-stderr>(.*?)</bash-stderr>`)
)

// shellOutput reads a bash mode record, which holds both streams:
// <bash-stdout>…</bash-stdout><bash-stderr>…</bash-stderr>. It joins them,
// stdout first, and reports output found only on stderr, as from a
// command that failed.
func shellOutput(text string) (string, bool) {
	var stdout, stderr string
	if m := bashStdout.FindStringSubmatch(text); m != nil {
		stdout = strings.TrimSpace(m[1])
	}
	if m := bashStderr.FindStringSubmatch(text); m != nil {
		stderr = strings.TrimSpace(m[1])
	}
	switch {
	case stdout == "":
		return stderr, stderr != ""
	case stderr == "":
		return stdout, false
	}
	return stdout + "\n" + stderr, false
}

func (p *Parser) classifyUserText(base Item, r record, text string) Item {
	it := base
	trimmed := strings.TrimSpace(text)
	notice := func(label, body string) Item {
		it.Kind, it.Label, it.Text = KindNotice, label, StripANSI(strings.TrimSpace(body))
		return it
	}
	origin := originKind(r.Origin)
	switch {
	case r.IsCompactSummary:
		it.Kind, it.Text = KindCompactSummary, text
		return it
	case origin == labelTaskNotification || strings.HasPrefix(trimmed, "<task-notification>"):
		return notice(labelTaskNotification, trimmed)
	case origin == "peer":
		return peerItem(it, r.Origin, text)
	case strings.HasPrefix(trimmed, "<command-name>") || strings.HasPrefix(trimmed, "<command-message>"):
		cmd := ""
		if m := commandName.FindStringSubmatch(trimmed); m != nil {
			cmd = strings.TrimSpace(m[1])
		}
		if m := commandArgs.FindStringSubmatch(trimmed); m != nil && strings.TrimSpace(m[1]) != "" {
			cmd += " " + strings.TrimSpace(m[1])
		}
		return notice("command", cmd)
	case strings.HasPrefix(trimmed, "[Request interrupted"):
		return notice("interrupted", trimmed)
	case deferredPattern.MatchString(trimmed):
		return notice("agent-manager", trimmed)
	}
	if m := tagged.FindStringSubmatch(trimmed); m != nil {
		switch m[1] {
		case "local-command-stdout", "local-command-stderr":
			return notice("command-output", m[2])
		case "bash-input":
			return notice("bash-input", m[2])
		case "bash-stdout", "bash-stderr":
			out, failed := shellOutput(trimmed)
			n := notice("bash-output", out)
			if failed {
				n.Meta = map[string]any{"stderr": true}
			}
			return n
		case "local-command-caveat", "system-reminder", "ide_opened_file", "ide_selection", "user-prompt-submit-hook":
			return notice(m[1], m[2])
		}
	}
	// A message sent while the agent worked, such as one to a running
	// subagent, arrives wrapped in Claude Code's note about it. It is the
	// user's own words, so it reads as their prompt.
	if m := midTurn.FindStringSubmatch(text); m != nil {
		it.Kind = KindUser
		it.Text, _ = unwrapPasted(strings.TrimSpace(m[1]))
		it.Meta = map[string]any{"source": "mid-turn"}
		return it
	}
	if r.IsMeta {
		return notice("injected", trimmed)
	}
	it.Kind = KindUser
	body, pasted := unwrapPasted(text)
	it.Text = body
	if m := preamblePattern.FindStringSubmatch(body); m != nil {
		it.Preamble, it.Text = m[1], m[2]
	}
	if r.PromptSource != "" || pasted {
		it.Meta = map[string]any{}
		if r.PromptSource != "" {
			it.Meta["source"] = r.PromptSource
		}
		if pasted {
			it.Meta["pasted"] = true
		}
	}
	return it
}

// unwrapPasted takes the paste tags out of a prompt, leaving the pasted
// words where they were typed, so the text reads, and compares with what
// was sent, as the user wrote it. The blank lines Claude Code adds around
// the tags go with them. It reports whether anything was unwrapped.
func unwrapPasted(text string) (string, bool) {
	if !strings.Contains(text, "<pasted_content ") {
		return text, false
	}
	out := pastedContent.ReplaceAllString(text, "$1")
	if out == text {
		return text, false
	}
	return strings.TrimSpace(out), true
}

func (p *Parser) assistant(base Item, r record, line []byte) []Item {
	m, ok := decodeMessage(r.Message)
	if !ok {
		return []Item{withBase(base, rawItem(line, "assistant record without a message"))}
	}
	base.MessageID = m.ID
	if m.ID != "" {
		key := m.ID + "\x00" + string(m.Content)
		if p.seenContent[key] {
			p.stats.Duplicates++
			return nil
		}
		p.seenContent[key] = true
	}
	text, blocks, ok := contentBlocks(m.Content)
	if !ok {
		return []Item{withBase(base, rawItem(line, "assistant content is neither text nor blocks"))}
	}
	if blocks == nil {
		it := base
		it.Kind, it.Text = KindText, text
		return []Item{it}
	}
	var items []Item
	for _, braw := range blocks {
		var b block
		if json.Unmarshal(braw, &b) != nil {
			items = append(items, withBase(base, rawItem(braw, "malformed content block")))
			continue
		}
		it := base
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) == "(no content)" {
				// Placeholder some versions write while a reply streams.
				continue
			}
			it.Kind, it.Text = KindText, b.Text
		case "thinking", "redacted_thinking":
			it.Kind, it.Text = KindThinking, b.Thinking
			if r.ThinkingMs != nil {
				it.Meta = map[string]any{"durationMs": *r.ThinkingMs}
			}
		case "tool_use", "server_tool_use":
			it.Kind = KindToolUse
			it.Tool = &ToolUse{ID: b.ID, Name: b.Name, Input: capJSON(b.Input)}
		default:
			it = withBase(base, rawItem(braw, "unknown assistant block "+b.Type))
			it.MessageID = m.ID
		}
		items = append(items, it)
	}
	attachUsage(items, m, r.Effort)
	return items
}

// attachUsage puts the turn's token usage on the record's last item, once.
// Context tokens are what the model read for this turn: fresh input plus
// cache reads and writes.
func attachUsage(items []Item, m message, effort string) {
	if m.Usage == nil || len(items) == 0 {
		return
	}
	last := &items[len(items)-1]
	if last.Meta == nil {
		last.Meta = map[string]any{}
	}
	u := map[string]any{
		"model":         m.Model,
		"contextTokens": m.Usage.Input + m.Usage.CacheRead + m.Usage.CacheCreation,
		"outputTokens":  m.Usage.Output,
	}
	if effort != "" {
		u["effort"] = effort
	}
	last.Meta["usage"] = u
}

func toolResult(b block, detail json.RawMessage) *ToolResult {
	res := &ToolResult{ToolUseID: b.ToolUseID, IsError: b.IsError}
	text, blocks, _ := contentBlocks(b.Content)
	if blocks != nil {
		var parts []string
		for _, braw := range blocks {
			var inner block
			if json.Unmarshal(braw, &inner) != nil {
				continue
			}
			switch inner.Type {
			case "text":
				parts = append(parts, inner.Text)
			case "image":
				parts = append(parts, "[image]")
			default:
				parts = append(parts, fmt.Sprintf("[%s]", inner.Type))
			}
		}
		text = strings.Join(parts, "\n")
	}
	text = StripANSI(text)
	if len(text) > maxContent {
		text, res.Truncated = text[:maxContent], true
	}
	res.Content = text
	res.Detail = slimDetail(detail)
	return res
}

// slimDetail drops whole-file copies from toolUseResult, strips ANSI codes
// and caps long strings, keeping the structured fields the viewer renders.
func slimDetail(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	if m, ok := v.(map[string]any); ok {
		delete(m, "originalFile")
	}
	out, err := json.Marshal(capStrings(v))
	if err != nil {
		return nil
	}
	return out
}

func capStrings(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, c := range t {
			t[k] = capStrings(c)
		}
	case []any:
		for i, c := range t {
			t[i] = capStrings(c)
		}
	case string:
		s := StripANSI(t)
		if len(s) > maxContent {
			return s[:maxContent] + "\n… (truncated)"
		}
		return s
	}
	return v
}

func capJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) <= maxContent {
		return raw
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	out, _ := json.Marshal(capStrings(v))
	return out
}

func system(base Item, r record) Item {
	it := base
	it.Kind, it.Label = KindSystem, r.Subtype
	if r.Subtype == "compact_boundary" {
		it.Kind = KindCompact
	}
	var text string
	if json.Unmarshal(r.Content, &text) == nil {
		it.Text = StripANSI(text)
	}
	m := map[string]any{}
	if r.DurationMs != nil {
		m["durationMs"] = *r.DurationMs
	}
	if r.Level != "" {
		m["level"] = r.Level
	}
	if c := r.CompactMetadata; c != nil {
		if c.PreTokens != nil {
			m["preTokens"] = *c.PreTokens
		}
		if c.Trigger != "" {
			m["trigger"] = c.Trigger
		}
	}
	if len(r.Error) > 0 && string(r.Error) != "null" {
		var e any
		if json.Unmarshal(r.Error, &e) == nil {
			m["error"] = e
		}
	}
	if len(m) > 0 {
		it.Meta = m
	}
	return it
}

func attachment(base Item, r record, line []byte) Item {
	var a map[string]any
	if json.Unmarshal(r.Attachment, &a) != nil {
		return withBase(base, rawItem(line, "attachment without a body"))
	}
	it := base
	it.Kind = KindAttachment
	it.Label, _ = a["type"].(string)
	if it.Label != "queued_command" {
		return it
	}
	// A prompt submitted while the agent was busy is recorded only as this
	// attachment, never as a user record, so it renders as the prompt itself.
	text := promptText(a["prompt"])
	origin, _ := a["origin"].(map[string]any)
	switch kind, _ := origin["kind"].(string); kind {
	case "human":
		it.Kind, it.Label, it.Text = KindUser, "", text
		it.Meta = map[string]any{"queued": true}
	case labelTaskNotification:
		it.Kind, it.Label, it.Text = KindNotice, labelTaskNotification, strings.TrimSpace(text)
	default:
		it.Text = text
	}
	return it
}

func promptText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		var parts []string
		for _, b := range t {
			if m, ok := b.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					parts = append(parts, s)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func meta(base Item, typ string, line []byte) Item {
	var all map[string]any
	_ = json.Unmarshal(line, &all)
	it := base
	it.Kind, it.Label = KindMeta, typ
	it.Meta = map[string]any{}
	for _, f := range metaFields[typ] {
		if v, ok := all[f]; ok {
			it.Meta[f] = v
		}
	}
	return it
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)

// StripANSI removes terminal escape sequences.
func StripANSI(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	return ansi.ReplaceAllString(s, "")
}
