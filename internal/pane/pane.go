// Package pane reads a dialog off an agent's screen and answers it with
// key presses. It is the one place Agent Desk drives the terminal UI
// directly, because agent-manager has no command for it yet
// (docs/upstream/README.md).
package pane

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"
)

// Dialog is a choice the agent's terminal is waiting on.
type Dialog struct {
	Question string   `json:"question,omitempty"`
	Options  []Option `json:"options"`
	Footer   string   `json:"footer"`
	// Multi is a question that takes several answers: its options are
	// checkboxes that Enter ticks, and Next moves on.
	Multi bool `json:"multi,omitempty"`
	// Steps are the tabs of a prompt with several questions, in order.
	Steps []Step `json:"steps,omitempty"`
	// Fingerprint identifies the dialog as drawn, apart from where its
	// cursor is. An answer carries the one it was given for, so it never
	// lands on a different dialog with the same options, such as the next
	// permission prompt.
	Fingerprint string `json:"fingerprint"`
}

// Step is one tab of a prompt with several questions. Done marks a
// question with an answer; Submit is the final review step. The plain
// screen does not show which tab is current (the terminal highlights it),
// so neither does a Step.
type Step struct {
	Label  string `json:"label"`
	Done   bool   `json:"done,omitempty"`
	Submit bool   `json:"submit,omitempty"`
	// Current is the question showing, known from the screen's colors.
	Current bool `json:"current,omitempty"`
}

// Option is one entry in the dialog's list. Index is its position in the
// list as the arrow keys walk it, which is what answers are given in.
type Option struct {
	Index    int    `json:"index"`
	Label    string `json:"label"`
	Selected bool   `json:"selected"`
	// Number is the number the screen shows, if any; Next has none.
	Number int `json:"number,omitempty"`
	// Free options are a text field in the dialog ("Type something."):
	// they are answered with text, not a key press.
	Free bool `json:"free,omitempty"`
	// Answered marks the question's current answer, which Claude Code shows
	// with a ✔ after the label when you return to an answered question.
	// The ✔ is not part of Label.
	Answered bool `json:"answered,omitempty"`
	// Text is what a free option's field already holds, such as an answer
	// typed before going back to the question; empty when it shows its
	// placeholder.
	Text string `json:"text,omitempty"`
	// Checked is set on a checkbox option, true when it is ticked.
	Checked *bool `json:"checked,omitempty"`
	// Next moves a several-answer question on to its next step.
	Next bool `json:"next,omitempty"`
	// Description is the dimmer text under the label, when there is one.
	Description string `json:"description,omitempty"`
}

var (
	// Key hints are matched in any case: Claude Code 2.1.347 writes them in
	// lowercase ("esc to cancel"), earlier versions capitalized.
	footerPattern = regexp.MustCompile(`(?i)enter to (?:confirm|select)|esc to cancel`)
	// settingsFooter ends a picker where Enter saves a setting, such as
	// Claude Code's model picker. It is not a question to answer: Enter
	// there would change the user's defaults.
	settingsFooter = regexp.MustCompile(`(?i)enter to save`)
	numbered       = regexp.MustCompile(`^(\s*)(❯)?\s*(\d{1,2})\.\s+(.+?)\s*$`)
	separator      = regexp.MustCompile(`^\s*[─╌━-]{10,}\s*$`)
	// freeLabel is an option that is a text field. "Chat about this" is not
	// one: choosing it declines the question and returns to the prompt.
	freeLabel = regexp.MustCompile(`^Type something`)
	checkbox  = regexp.MustCompile(`^\[(.)\]\s+(.+)$`)
	// nextLine is the unnumbered row that ends a several-answer question: Next
	// when more questions follow, Submit when it is the only or last one.
	nextLine = regexp.MustCompile(`^\s*(❯)?\s*(Next|Submit)\s*$`)
	stepItem = regexp.MustCompile(`^([☐☒✔])\s+(.+)$`)
	gap      = regexp.MustCompile(`\s{2,}`)
)

// footerLines is how far up from the bottom the footer is looked for, the
// same window the send gate uses.
const footerLines = 8

// maxScan bounds how far above the footer options are looked for.
const maxScan = 40

// Parse finds a dialog on a plain-text screen, or returns nil.
func Parse(screen string) *Dialog {
	lines, gaps := nonBlank(screen)
	footer := -1
	for i := len(lines) - 1; i >= max(len(lines)-footerLines, 0); i-- {
		if footerPattern.MatchString(lines[i]) {
			footer = i
			break
		}
	}
	footerText := ""
	bare := false
	if footer >= 0 {
		footerText = strings.TrimSpace(lines[footer])
		if settingsFooter.MatchString(footerText) {
			return nil
		}
	} else if reviewScreen(lines) {
		// Claude Code's last step of a multi-question prompt has no
		// footer; the options end the screen.
		footer = len(lines)
	} else if menuScreen(lines) {
		// Some dialogs, such as the one that exits plan mode, draw no
		// footer either.
		footer, bare = len(lines), true
	} else {
		return nil
	}
	top := max(footer-maxScan, 0)
	d := &Dialog{Footer: footerText}
	first := numberedOptions(lines, top, footer, d)
	if first < 0 {
		first = markedOptions(lines, top, footer, d)
	}
	if first < 0 {
		if bare {
			return nil
		}
		d.Fingerprint = fingerprint(lines[top:min(footer+1, len(lines))])
		return d
	}
	d.Fingerprint = fingerprint(lines[dialogTop(lines, top, first):min(footer+1, len(lines))])
	d.Question = question(lines, gaps, top, first, screenWidth(lines))
	if submitOption.MatchString(lines[first]) && (first == 0 || !reviewPrompt.MatchString(strings.TrimSpace(lines[first-1]))) {
		// Claude Code left the prompt line out; what is above the options
		// is the list of answers, not the question.
		d.Question = "Ready to submit your answers?"
	}
	d.Steps = steps(lines, top, first)
	typedField(d)
	return d
}

// dialogTop is where the dialog's box starts: the nearest solid rule above
// its first option, or the scan's top when there is none.
func dialogTop(lines []string, top, first int) int {
	for i := first - 1; i >= top; i-- {
		if solidRule.MatchString(lines[i]) {
			return i
		}
	}
	return top
}

var solidRule = regexp.MustCompile(`^\s*─{10,}\s*$`)

// fingerprint hashes a dialog's lines with the cursor taken out, so moving
// the selection keeps it and any other change, such as a different command
// to approve or a ticked box, does not.
func fingerprint(lines []string) string {
	h := sha256.New()
	for _, l := range lines {
		l = strings.TrimRightFunc(strings.ReplaceAll(l, "❯", " "), unicode.IsSpace)
		h.Write([]byte(l))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

// chatOption is the row under a question's text field that declines the
// question.
const chatOption = "Chat about this"

// typedField finds a question's text field once it holds text. Claude Code
// then shows the text in place of "Type something", so the field is known
// by where it sits: the row just above "Chat about this", or in a question
// that takes several answers, the checkbox row just above Next. Options a
// question offers carry a description, and the field never does, so a
// described row there is an option. Text is what the field holds.
func typedField(d *Dialog) {
	for i := 1; i < len(d.Options); i++ {
		o, below := &d.Options[i-1], d.Options[i]
		if o.Free || o.Description != "" || o.Next {
			continue
		}
		single := below.Label == chatOption && o.Checked == nil
		multi := d.Multi && below.Next && o.Checked != nil
		if single || multi {
			o.Free = true
		}
	}
	for i := range d.Options {
		o := &d.Options[i]
		if !o.Free {
			continue
		}
		if !freeLabel.MatchString(o.Label) {
			o.Text = o.Label
		}
	}
}

// reviewPrompt is the question on Claude Code's review step for a prompt
// with several questions.
var reviewPrompt = regexp.MustCompile(`^Ready to submit your answers\?$`)

// submitOption and cancelOption are the two options that end a review
// step, whatever else the screen shows above them.
var (
	submitOption = regexp.MustCompile(`^\s*(?:❯\s*)?1\.\s+Submit answers\s*$`)
	cancelOption = regexp.MustCompile(`^\s*(?:❯\s*)?2\.\s+Cancel\s*$`)
)

// endOfMenu is where a screen's content ends, below any closing rules.
func endOfMenu(lines []string) int {
	end := len(lines)
	for end > 0 && isRule(lines[end-1]) {
		end--
	}
	return end
}

// menuScreen reports a menu that ends the screen with no footer: numbered
// options, one under the ❯ cursor, at the bottom. The prompt box never ends
// that way, so a cursor on a numbered row is a menu being asked.
func menuScreen(lines []string) bool {
	end := endOfMenu(lines)
	count, cursor := 0, false
	for i := end - 1; i >= max(end-2*footerLines, 0); i-- {
		m := numbered.FindStringSubmatch(lines[i])
		if m == nil {
			// An option's description sits indented under it.
			if count > 0 && strings.HasPrefix(lines[i], "       ") {
				continue
			}
			break
		}
		count++
		cursor = cursor || m[2] != ""
		if atoi(m[3]) == 1 {
			break
		}
	}
	return count >= 2 && cursor
}

// reviewScreen reports a review step: the prompt line just above the
// numbered options that end the screen, or, when Claude Code leaves that
// line out, Submit answers and Cancel as the last two options.
func reviewScreen(lines []string) bool {
	if end := endOfMenu(lines); end >= 2 && cancelOption.MatchString(lines[end-1]) && submitOption.MatchString(lines[end-2]) {
		return true
	}
	for i := len(lines) - 1; i >= max(len(lines)-footerLines, 0); i-- {
		l := strings.TrimSpace(lines[i])
		if reviewPrompt.MatchString(l) {
			return true
		}
		// A rule can close the screen below the options.
		if isRule(lines[i]) {
			continue
		}
		if !numbered.MatchString(lines[i]) {
			return false
		}
	}
	return false
}

// nextOption is the row that moves a several-answer question on, labelled as
// the screen labels it.
func nextOption(line string) Option {
	m := nextLine.FindStringSubmatch(line)
	return Option{Label: m[2], Next: true, Selected: m[1] != ""}
}

// numberedOptions walks up from the footer collecting "N. label" lines down
// to 1, skipping descriptions and separators between them. It returns the
// line of option 1, or -1.
func numberedOptions(lines []string, top, footer int, d *Dialog) int {
	want := 0
	var opts []Option
	var lineOf []int
	first := -1
	for i := footer - 1; i >= top; i-- {
		m := numbered.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		n := atoi(m[3])
		if want != 0 && n != want-1 {
			break
		}
		o := option(n-1, m[4], m[2] != "")
		o.Number = n
		opts = append(opts, o)
		lineOf = append(lineOf, i)
		want, first = n, i
		if n == 1 {
			break
		}
	}
	if want != 1 {
		return -1
	}
	// A several-answer question lists Next, unnumbered, among the options;
	// it takes its place in the arrow-key order.
	next := -1
	for i := first + 1; i < footer; i++ {
		if nextLine.MatchString(lines[i]) {
			next = i
			break
		}
	}
	// The lines between an option and the next one, indented past its
	// label, describe it.
	for i := range opts {
		end := footer
		if i > 0 {
			end = lineOf[i-1]
		}
		if next > lineOf[i] && next < end {
			end = next
		}
		opts[i].Description = description(lines, lineOf[i], end)
	}
	for i := len(opts) - 1; i >= 0; i-- {
		if next >= 0 && lineOf[i] > next {
			d.Options = append(d.Options, nextOption(lines[next]))
			next = -1
		}
		d.Options = append(d.Options, opts[i])
	}
	if next >= 0 {
		d.Options = append(d.Options, nextOption(lines[next]))
	}
	for i := range d.Options {
		d.Options[i].Index = i
		if d.Options[i].Checked != nil || d.Options[i].Next {
			d.Multi = true
		}
	}
	return first
}

// description joins the lines after an option's line, up to end, that are
// indented past the option's number.
func description(lines []string, at, end int) string {
	indent := indentOf(strings.Replace(lines[at], "❯", " ", 1))
	var parts []string
	for i := at + 1; i < end; i++ {
		l := lines[i]
		if isRule(l) || indentOf(l) <= indent+2 {
			break
		}
		parts = append(parts, strings.TrimSpace(l))
	}
	return strings.Join(parts, " ")
}

// markedOptions reads an unnumbered list: the line holding the selection
// marker and its neighbours whose text starts in the same column.
func markedOptions(lines []string, top, footer int, d *Dialog) int {
	sel := -1
	for i := footer - 1; i >= top; i-- {
		if strings.HasPrefix(strings.TrimLeftFunc(lines[i], unicode.IsSpace), "❯") {
			sel = i
			break
		}
	}
	if sel < 0 {
		return -1
	}
	col := textColumn(lines[sel])
	start, end := sel, sel
	for start-1 >= top && isSibling(lines[start-1], col) {
		start--
	}
	for end+1 < footer && isSibling(lines[end+1], col) {
		end++
	}
	for i := start; i <= end; i++ {
		label := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), "❯"))
		d.Options = append(d.Options, option(i-start, label, i == sel))
	}
	return start
}

func option(index int, label string, selected bool) Option {
	// Spaces collapse: Claude Code draws a text field's cursor as one more
	// space, so the same row reads the same with the cursor on it or not.
	label = strings.Join(strings.Fields(label), " ")
	o := Option{Index: index, Label: label, Selected: selected}
	if m := checkbox.FindStringSubmatch(label); m != nil {
		ticked := m[1] != " "
		o.Label, o.Checked = m[2], &ticked
	} else if l, ok := strings.CutSuffix(label, " ✔"); ok {
		o.Label, o.Answered = l, true
	}
	o.Free = freeLabel.MatchString(o.Label)
	return o
}

// textColumn is where the label starts on a line with the marker.
func textColumn(line string) int {
	r := []rune(line)
	for i, c := range r {
		if c == '❯' {
			j := i + 1
			for j < len(r) && unicode.IsSpace(r[j]) {
				j++
			}
			return j
		}
	}
	return 0
}

func isSibling(line string, col int) bool {
	r := []rune(line)
	if len(r) <= col || isRule(line) {
		return false
	}
	for _, c := range r[:col] {
		if !unicode.IsSpace(c) {
			return false
		}
	}
	return !unicode.IsSpace(r[col])
}

// maxQuestionLines bounds how much text above the options is taken as the
// question.
const maxQuestionLines = 12

// question is the block of text just above the options: the nearest line
// that is not a separator, and the lines above it at the same indentation,
// up to a separator, a tab bar, a box edge, the input prompt or a change of
// indentation. The terminal wraps long questions over several lines; those
// are joined with spaces, while lines that ended early keep their breaks
// and blank lines become paragraph breaks.
func question(lines []string, gaps []bool, top, first, width int) string {
	last := -1
	for i := first - 1; i >= top && i >= first-4; i-- {
		if !isRule(lines[i]) {
			last = i
			break
		}
	}
	if last < 0 {
		return ""
	}
	indent := indentOf(unbar(lines[last]))
	start := last
	for i := last - 1; i >= top && last-i < maxQuestionLines; i-- {
		l := unbar(lines[i])
		if indentOf(l) != indent || !questionLine(l) {
			break
		}
		start = i
	}
	var b strings.Builder
	for i := start; i <= last; i++ {
		text := strings.TrimSpace(unbar(lines[i]))
		if i > start {
			prev := []rune(strings.TrimRight(lines[i-1], " "))
			word, _, _ := strings.Cut(text, " ")
			switch {
			case gaps[i]:
				b.WriteString("\n\n")
			case len(prev)+1+len([]rune(word)) > width:
				b.WriteString(" ")
			default:
				b.WriteString("\n")
			}
		}
		b.WriteString(text)
	}
	return b.String()
}

// steps reads the tab bar above a prompt with several questions, such as
// "←  ☒ Checks  ☐ Timing  ✔ Submit  →". A bar with one tab is a single
// question and gives no steps.
func steps(lines []string, top, first int) []Step {
	for i := first - 1; i >= top; i-- {
		t := strings.TrimSpace(lines[i])
		t = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(t, "←"), "→"))
		var out []Step
		for _, item := range gap.Split(t, -1) {
			m := stepItem.FindStringSubmatch(strings.TrimSpace(item))
			if m == nil {
				out = nil
				break
			}
			out = append(out, Step{Label: m[2], Done: m[1] == "☒", Submit: m[1] == "✔"})
		}
		if len(out) == 0 {
			continue
		}
		if len(out) < 2 {
			return nil
		}
		return out
	}
	return nil
}

// isRule reports a horizontal rule: dashes alone, or Claude Code's rule
// with the session's title drawn into it ("──── s3 Fidelity ─").
func isRule(l string) bool {
	return separator.MatchString(l) || titledRule(l)
}

// titledRule reports a line of at least 20 box-drawing dashes that starts
// with them and carries a short title.
func titledRule(l string) bool {
	t := strings.TrimSpace(l)
	if !strings.HasPrefix(t, "──") {
		return false
	}
	dashes := strings.Count(t, "─")
	rest := len([]rune(t)) - dashes
	return dashes >= 20 && rest <= 80
}

// unbar replaces the bar Claude Code draws down the left of a question
// (│ or ▎) with a space, keeping the text where it was.
func unbar(l string) string {
	t := strings.TrimLeft(l, " ")
	for _, bar := range []string{"│", "▎", "┃"} {
		if rest, ok := strings.CutPrefix(t, bar); ok && !strings.Contains(rest, bar) {
			return l[:len(l)-len(t)] + " " + rest
		}
	}
	return l
}

// questionLine reports whether a line can be part of a question: not a
// separator, tab bar, box edge or the input prompt.
func questionLine(l string) bool {
	t := strings.TrimSpace(l)
	if isRule(l) || strings.HasPrefix(t, "❯") || strings.HasPrefix(t, "←") {
		return false
	}
	return !strings.ContainsAny(t, "☐☒✔│╭╰┃")
}

func indentOf(l string) int {
	return len(l) - len(strings.TrimLeft(l, " "))
}

// screenWidth is the terminal width, from the widest line; separators span
// it.
func screenWidth(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, len([]rune(l)))
	}
	return w
}

// nonBlank returns the screen's non-blank lines, and for each whether blank
// lines came before it.
func nonBlank(screen string) ([]string, []bool) {
	var out []string
	var gaps []bool
	gap := false
	for _, l := range strings.Split(screen, "\n") {
		if strings.TrimSpace(l) == "" {
			gap = len(out) > 0
			continue
		}
		out = append(out, strings.TrimRight(l, " \t"))
		gaps = append(gaps, gap)
		gap = false
	}
	return out, gaps
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

// Moves returns the key presses that select option index and confirm it,
// starting from the current selection.
// stepKeys presses key (Left or Right) times times to move between
// questions. Claude Code's question tabs ignore Left and Right while its
// text field has the focus, where they move the cursor, so the selection
// first moves up off the text option.
func (d *Dialog) stepKeys(key string, times int) []string {
	var keys []string
	for _, o := range d.Options {
		if o.Selected && o.Free && o.Index > 0 {
			keys = append(keys, "Up")
		}
	}
	for range times {
		keys = append(keys, key)
	}
	return keys
}

// hasCursor reports a dialog with its selection drawn on an option.
func (d *Dialog) hasCursor() bool {
	for _, o := range d.Options {
		if o.Selected {
			return true
		}
	}
	return false
}

func (d *Dialog) Moves(index int) []string {
	cur := 0
	for _, o := range d.Options {
		if o.Selected {
			cur = o.Index
		}
	}
	var keys []string
	for ; cur < index; cur++ {
		keys = append(keys, "Down")
	}
	for ; cur > index; cur-- {
		keys = append(keys, "Up")
	}
	return append(keys, "Enter")
}
