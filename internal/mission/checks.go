package mission

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Work's expansion: what a Work step says has to be true for it to be done
// (its checks), whose crew it carries on from, and how long it has (its
// limit). Once its crew report done, ws runs each check that's a command,
// in the step's capsule, and has an agent who didn't do the work (the
// judge) judge the rest: met, unmet, or can't tell, with what shows it.
// Every round is kept on the step's record. All met, ws passes the step;
// otherwise it's the orchestrator's call, by the process, or yours. ws
// holds the step's clock from when crew start on it, and says once when it
// runs out.

// Check is one thing a Work step says has to be true for it to be done.
type Check struct {
	// Text is the check as written.
	Text string `json:"text"`
	// Command is the command in backticks of a check ws runs, and Expect
	// whether it's to pass or fail (CheckPasses, CheckFails); "" for a
	// check in words, which the judge judges.
	Command string `json:"command,omitempty"`
	Expect  string `json:"expect,omitempty"`
	// Yours is a check of a Verify step that the verifier doesn't settle:
	// it's the user's, with what the verifier left to help.
	Yours bool `json:"yours,omitempty"`
	// Until is a Wait's check that's an event, as events.ParseMatch reads
	// one (pr.merged pr=api#212): it's met by one ws keeps once the
	// mission's reached the step, or by how things stand when it does.
	Until string `json:"until,omitempty"`
}

// What a command check expects of its command.
const (
	CheckPasses = "passes"
	CheckFails  = "fails"
)

// Run reports whether ws runs the check (it's a command), rather than the
// judge judging it.
func (c Check) Run() bool { return c.Command != "" }

// Heard reports whether the check is an event ws waits to hear of
// (Until), rather than a command it runs.
func (c Check) Heard() bool { return c.Until != "" }

// runRecipe is a command that asks for one of a repo's own recipes, and
// nothing more: ws run test.
var runRecipe = regexp.MustCompile(`^ws\s+run\s+([a-z0-9][a-z0-9_-]*)$`)

// RecipeOf is the recipe a command asks for when it's `ws run <recipe>`
// alone, or "": a check's that's a recipe's task is that task's run, and
// a bundle's try: that's one is the user's to start with a button.
func RecipeOf(command string) string {
	if m := runRecipe.FindStringSubmatch(strings.TrimSpace(command)); m != nil {
		return m[1]
	}
	return ""
}

// runRecipeArgs is a command that asks for one of a repo's own recipes
// with args after --: ws run test -- -run TestFoo.
var runRecipeArgs = regexp.MustCompile(`^ws\s+run\s+([a-z0-9][a-z0-9_-]*)\s+--(?:\s+(.*))?$`)

// RecipeArgsOf is the recipe a command asks for, and its args, when it's
// `ws run <recipe>` alone or with args after -- (`ws run test -- -run
// 'Foo|Bar'`), each word as the shell reads it: ok is false for any other
// command, or args with more in them than words (a pipe, a $variable),
// which are the shell's to run.
func RecipeArgsOf(command string) (recipe string, args []string, ok bool) {
	if r := RecipeOf(command); r != "" {
		return r, nil, true
	}
	m := runRecipeArgs.FindStringSubmatch(strings.TrimSpace(command))
	if m == nil {
		return "", nil, false
	}
	args, ok = shellWords(m[2])
	if !ok {
		return "", nil, false
	}
	return m[1], args, true
}

// shellWords is s split into words as /bin/sh would, where it's only
// words: plain, in single or double quotes, or with a \ before a
// character. ok is false for what the shell does more with ($, `, a
// pipe, a redirect, a ; or &, a pattern, a quote left open).
func shellWords(s string) (words []string, ok bool) {
	var word strings.Builder
	in := false // a word is begun, if only by ''
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			if in {
				words, in = append(words, word.String()), false
				word.Reset()
			}
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return nil, false
			}
			word.WriteString(s[i+1 : i+1+end])
			i, in = i+1+end, true
		case c == '"':
			i++
			for ; i < len(s) && s[i] != '"'; i++ {
				switch {
				case s[i] == '$' || s[i] == '`':
					return nil, false
				case s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`", s[i+1]) >= 0:
					i++
				}
				word.WriteByte(s[i])
			}
			if i >= len(s) {
				return nil, false
			}
			in = true
		case c == '\\':
			if i+1 >= len(s) {
				return nil, false
			}
			i++
			word.WriteByte(s[i])
			in = true
		case strings.IndexByte("$`|&;<>()*?[]{}~#!", c) >= 0:
			return nil, false
		default:
			word.WriteByte(c)
			in = true
		}
	}
	if in {
		words = append(words, word.String())
	}
	return words, true
}

// checkCommand is a check that's a command: `go test ./...` passes.
var checkCommand = regexp.MustCompile("^`([^`]+)`\\s+(passes|fails)\\b\\s*(.*)$")

// parseCheck reads a check: a command, or words for the judge. It says
// what's wrong, or "".
func parseCheck(v string) (Check, string) {
	v = strings.TrimSpace(v)
	m := checkCommand.FindStringSubmatch(v)
	if m == nil {
		return Check{Text: v}, ""
	}
	if rest := strings.Trim(m[3], " .;,"); rest != "" {
		return Check{}, fmt.Sprintf("check: %q: a command check is a command in backticks, then passes or fails, and nothing more: put %q in a check of its own", v, rest)
	}
	return Check{Text: v, Command: strings.TrimSpace(m[1]), Expect: m[2]}, ""
}

// What a check came to.
const (
	CheckMet      = "met"
	CheckUnmet    = "unmet"
	CheckCantTell = "can't tell"
	// CheckYours is what a verifier says of a check that's the user's to
	// settle (Check.Yours): it's left for them.
	CheckYours = "yours"
)

// CheckResult is what a check came to in a round, and what shows it.
type CheckResult struct {
	Check  string `toml:"check" json:"check"`
	Result string `toml:"result" json:"result"` // CheckMet, CheckUnmet or CheckCantTell
	// Evidence is what shows it: the end of the command's output and how
	// it exited, or what the judge says.
	Evidence string `toml:"evidence,omitempty" json:"evidence,omitempty"`
	// By is who said: ws (a command it ran), or the judge (its harness and
	// model).
	By string `toml:"by" json:"by"`
	// Run is the run ws kept of a command it ran (internal/runs), by its
	// ref: all it printed, how long it took, and the reports it wrote, for
	// as long as the run's kept.
	Run string `toml:"run,omitempty" json:"run,omitempty"`
}

// How is how the check went, in a line: for a command ws ran, how it
// ended ("passed in 12s", "failed (exit 1) in 40s"), without what it
// printed; for a judge's or a verifier's, the first line of what they said.
func (r CheckResult) How() string {
	first, _, _ := strings.Cut(strings.TrimSpace(r.Evidence), "\n")
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(first), ":"))
}

// Printed is the end of what a command ws ran printed, as kept with the
// result (the lines after How): "" for one that printed nothing, or for a
// check ws didn't run.
func (r CheckResult) Printed() string {
	if r.By != "ws" {
		return ""
	}
	_, rest, _ := strings.Cut(strings.TrimSpace(r.Evidence), "\n")
	return strings.TrimSpace(rest)
}

// Said is what an agent is told the check came to, on one line, cut to
// about n bytes. A command ws ran and met is how it went and no more: what
// it printed shows nothing a pass doesn't, and is kept on its run for
// anyone who wants it. One that wasn't met is how it went and the end of
// what it printed, where a failure says itself, with where the rest is
// kept. What a judge or a verifier said is as they said it.
func (r CheckResult) Said(n int) string {
	if r.By != "ws" {
		return clipStart(oneLineOf(r.Evidence), n)
	}
	how := r.How()
	if r.Result == CheckMet {
		return how
	}
	s := how
	if p := oneLineOf(r.Printed()); p != "" {
		s += ": " + clipEnd(p, n-len(how))
	}
	if r.Run != "" {
		s += fmt.Sprintf(" (all it printed: `ws run logs %s`)", r.Run)
	}
	return s
}

// clipStart is s to about n bytes, from its start.
func clipStart(s string, n int) string {
	if n < 1 {
		n = 1
	}
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

// clipEnd is s to about n bytes, from its end: where a command's output
// says how it failed.
func clipEnd(s string, n int) string {
	if n < 1 {
		n = 1
	}
	if len(s) <= n {
		return s
	}
	cut := len(s) - n
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut++
	}
	return "…" + strings.TrimLeft(strings.TrimPrefix(s[cut:], "…"), " ")
}

// CheckRound is a Work step's checks, run and judged once its crew
// reported done.
type CheckRound struct {
	N    int    `toml:"n" json:"n"`       // from 1
	Crew string `toml:"crew" json:"crew"` // whose done it checked
	// Done is which of their dones it checked (Crew.DoneKey).
	Done    string `toml:"done,omitempty" json:"done,omitempty"`
	Capsule string `toml:"capsule" json:"capsule"` // where: repo/name
	Commit  string `toml:"commit,omitempty" json:"commit,omitempty"`
	// Tree is the files the round ran on, as git names them (the commit's
	// tree), where the capsule had nothing uncommitted: "" where it had,
	// or isn't a repo. A command met on a tree needn't be run on it again.
	Tree    string        `toml:"tree,omitempty" json:"tree,omitempty"`
	Results []CheckResult `toml:"results" json:"results"`
	At      time.Time     `toml:"at" json:"at"`
}

// MetOn is the latest round of the step's checks, in capsule, in which ws
// ran the command check and it was met on the files tree names: what a
// round on the same files can take as it stands. tree "" is no files
// known, and matches nothing.
func (r *StageRecord) MetOn(capsule, tree, check string) (CheckRound, CheckResult, bool) {
	if r == nil || tree == "" {
		return CheckRound{}, CheckResult{}, false
	}
	for _, round := range slices.Backward(r.Checks) {

		if round.Capsule != capsule || round.Tree != tree {
			continue
		}
		for _, res := range round.Results {
			if res.Check == check && res.By == "ws" && res.Result == CheckMet {
				return round, res, true
			}
		}
	}
	return CheckRound{}, CheckResult{}, false
}

// Met reports whether every check was met.
func (r CheckRound) Met() bool {
	for _, c := range r.Results {
		if c.Result != CheckMet {
			return false
		}
	}
	return len(r.Results) > 0
}

// With is the round's checks that came to result.
func (r CheckRound) With(result string) []CheckResult {
	var out []CheckResult
	for _, c := range r.Results {
		if c.Result == result {
			out = append(out, c)
		}
	}
	return out
}

// Summary is the round in a line: "2 of 3 met; unmet: the cause is named".
func (r CheckRound) Summary() string {
	met := len(r.With(CheckMet))
	s := fmt.Sprintf("%d of %d met", met, len(r.Results))
	for _, result := range []string{CheckUnmet, CheckCantTell, CheckYours} {
		var texts []string
		for _, c := range r.With(result) {
			texts = append(texts, clipCheck(c.Check))
		}
		if len(texts) > 0 {
			s += "; " + result + ": " + strings.Join(texts, "; ")
		}
	}
	return s
}

func clipCheck(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return s
}

// LatestChecks is the step's latest round of checks, if it's had one.
func (r *StageRecord) LatestChecks() (CheckRound, bool) {
	if r == nil || len(r.Checks) == 0 {
		return CheckRound{}, false
	}
	return r.Checks[len(r.Checks)-1], true
}

// checkedFor reports whether a round of the step's checks was run on
// crew id's done: they've handed it over once.
func (r *StageRecord) checkedFor(id string) bool {
	if r == nil {
		return false
	}
	for _, round := range r.Checks {
		if round.Crew == id {
			return true
		}
	}
	return false
}

// ChecksMet reports whether the step's latest round of checks was all
// met: what lets the orchestrator pass a step with checks.
func (s StageState) ChecksMet() bool {
	r, ok := s.Record.LatestChecks()
	return ok && r.Met()
}

// RecordChecks keeps a round of step n's checks on its record, numbered,
// and logs it.
func (s Store) RecordChecks(slug string, n int, round CheckRound) (CheckRound, error) {
	brief, _ := s.ReadBrief(slug)
	var kept CheckRound
	if _, err := s.Update(slug, func(m *Mission) error {
		states, _ := m.StageProgress(brief)
		st, err := PickStage(states, n)
		if err != nil {
			return err
		}
		r := recordFor(m, m.Route(brief), st.Stage)
		round.N = len(r.Checks) + 1
		if round.At.IsZero() {
			round.At = now()
		}
		r.Checks = append(r.Checks, round)
		kept = round
		if m.Checking != nil && m.Checking.Step == n {
			m.Checking = nil // what was running is the round now
		}
		return nil
	}); err != nil {
		return CheckRound{}, err
	}
	return kept, s.AppendLog(slug, Event{Kind: EventChecks, Crew: "ws", Text: fmt.Sprintf("step %d's checks, round %d (%s's done): %s", n, kept.N, kept.Crew, kept.Summary())})
}

// SetVerifyHead records the commit a Verify step's capsule is at as its
// verifier starts: what the verifier's bundle has to be of.
func (s Store) SetVerifyHead(slug string, n int, head string) error {
	brief, _ := s.ReadBrief(slug)
	_, err := s.Update(slug, func(m *Mission) error {
		states, _ := m.StageProgress(brief)
		st, err := PickStage(states, n)
		if err != nil {
			return err
		}
		recordFor(m, m.Route(brief), st.Stage).VerifyHead = head
		return nil
	})
	return err
}

// The limit: how long a Work step's crew have.

// limitPart is a number and its unit, at the start of a limit: 1h, 45m.
var limitPart = regexp.MustCompile(`^(\d+)\s*([A-Za-z]+)\s*`)

// ParseLimit reads how long, from the start of v (45m, 1h, 1h30m, 2
// hours), and the words after it.
func ParseLimit(v string) (time.Duration, string, bool) {
	rest := strings.TrimSpace(v)
	var d time.Duration
	for {
		m := limitPart.FindStringSubmatch(rest)
		if m == nil {
			break
		}
		var unit time.Duration
		switch strings.ToLower(m[2]) {
		case "h", "hr", "hrs", "hour", "hours":
			unit = time.Hour
		case "m", "min", "mins", "minute", "minutes":
			unit = time.Minute
		}
		if unit == 0 {
			break
		}
		n, _ := strconv.Atoi(m[1])
		d += time.Duration(n) * unit
		rest = rest[len(m[0]):]
	}
	if d <= 0 {
		return 0, "", false
	}
	return d, strings.TrimSpace(strings.TrimLeft(rest, ",;.:- ")), true
}

// FormatLimit is a duration as a limit says it: 45m, 1h, 1h30m.
func FormatLimit(d time.Duration) string {
	d = d.Round(time.Minute)
	h, m := int(d.Hours()), int(d.Minutes())%60
	switch {
	case h == 0:
		return fmt.Sprintf("%dm", m)
	case m == 0:
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%dm", h, m)
}

// SetLimit sets when step n's time runs out: from now, d. Shorter only
// (crew setting themselves less time) keeps an earlier deadline. It
// clears the step's being out of time, and says when it runs out.
func (s Store) SetLimit(slug string, n int, d time.Duration, by string, shorterOnly bool) (time.Time, error) {
	brief, _ := s.ReadBrief(slug)
	var deadline time.Time
	if _, err := s.Update(slug, func(m *Mission) error {
		states, _ := m.StageProgress(brief)
		st, err := PickStage(states, n)
		if err != nil {
			return err
		}
		if st.Accepted() {
			return fmt.Errorf("%s %d has already passed", st.Noun(), st.N)
		}
		r := recordFor(m, m.Route(brief), st.Stage)
		deadline = now().Add(d)
		if shorterOnly && r.Deadline != nil && r.Deadline.Before(deadline) {
			deadline = *r.Deadline
			return nil
		}
		r.Deadline, r.OutOfTime = &deadline, nil
		return nil
	}); err != nil {
		return time.Time{}, err
	}
	return deadline, s.AppendLog(slug, Event{Kind: EventLimit, Crew: by, Text: fmt.Sprintf("step %d's time runs out at %s", n, deadline.Local().Format("15:04"))})
}

// OutOfTime is a step whose limit has run out while its crew are on it.
type OutOfTime struct {
	Step     StageState
	Deadline time.Time
}

// RanOutOfTime is the step the mission is at, when its time has run out
// (at now) and ws hasn't said so yet: its crew started on it, and it isn't
// passed.
func (m *Mission) RanOutOfTime(brief string, at time.Time) (OutOfTime, bool) {
	states, _ := m.StageProgress(brief)
	cur, ok := CurrentStage(states)
	if !ok || cur.Record == nil || cur.Record.Deadline == nil || cur.Record.OutOfTime != nil || at.Before(*cur.Record.Deadline) {
		return OutOfTime{}, false
	}
	return OutOfTime{Step: cur, Deadline: *cur.Record.Deadline}, true
}

// MarkOutOfTime records that step n's time has run out (at), once: it
// reports false if it had been said already (or it's been given more time
// since).
func (s Store) MarkOutOfTime(slug string, n int, at time.Time) (bool, error) {
	brief, _ := s.ReadBrief(slug)
	marked := false
	if _, err := s.Update(slug, func(m *Mission) error {
		o, ok := m.RanOutOfTime(brief, at)
		if !ok || o.Step.N != n {
			return nil
		}
		r := recordFor(m, m.Route(brief), o.Step.Stage)
		r.OutOfTime, marked = &at, true
		return nil
	}); err != nil || !marked {
		return false, err
	}
	return true, s.AppendLog(slug, Event{Kind: EventLimit, Crew: "ws", Text: fmt.Sprintf("step %d is out of time", n)})
}

// UncheckedDone is crew who reported done at the step the mission is at, a
// Work step with checks, whose done its checks haven't been run for yet:
// what ws runs them for. The latest such crew, if any.
func (m *Mission) UncheckedDone(brief string) (StageState, string, bool) {
	states, _ := m.StageProgress(brief)
	cur, ok := CurrentStage(states)
	// A Work step with checks, or a Verify step, whose crew are its
	// verifiers: their done is their bundle, handed over.
	settled := ok && cur.Step != nil && (cur.Step.Type == StepWork && len(cur.Step.Checks) > 0 || cur.Step.Type == StepVerify)
	if !settled || cur.Record == nil {
		return StageState{}, "", false
	}
	checked := func(c Crew) bool {
		for _, r := range cur.Record.Checks {
			if r.Crew == c.ID && (r.Done == c.DoneKey() || r.Done == "" && !r.At.Before(*c.StatusAt)) {
				return true
			}
		}
		return false
	}
	for _, v := range slices.Backward(cur.Record.Crew) {
		c, ok := m.CrewByID(v)
		if !ok || c.Role != "" || c.Status != CrewDone || c.StatusAt == nil || checked(c) {
			continue
		}
		return cur, c.ID, true
	}
	return StageState{}, "", false
}

// ChecksUnmet is the Work step the mission is at whose checks came round
// not all met, with that round, while the crew whose done it checked have
// left it there: they've reported done, or ended, and haven't been sent
// back. ws passes such a step only once every check is met, and neither
// the orchestrator nor the planner can change that (one can't accept it,
// the other can't change a step that's begun), so it's the user's to pass
// as it is whenever nobody's putting it right.
func (m *Mission) ChecksUnmet(brief string) (StageState, CheckRound, bool) {
	states, _ := m.StageProgress(brief)
	cur, ok := CurrentStage(states)
	if !ok || cur.Step == nil || cur.Step.Type != StepWork || len(cur.Step.Checks) == 0 || cur.Record == nil || len(cur.Instances()) > 0 {
		// A step that runs in several repos is passed run by run.
		return StageState{}, CheckRound{}, false
	}
	round, ok := cur.Record.LatestChecks()
	if !ok || round.Met() {
		return StageState{}, CheckRound{}, false
	}
	if c, ok := m.CrewByID(round.Crew); ok && c.Ended == nil && c.Status != CrewDone {
		return StageState{}, CheckRound{}, false // sent back: it's theirs again
	}
	if d := m.Dispatch; d != nil && d.Stage == cur.N {
		return StageState{}, CheckRound{}, false // sent back: fresh crew are queued for it
	}
	return cur, round, true
}

// DoneKey says which of crew's dones it's at, for telling one apart from
// the next: when, and what it said.
func (c Crew) DoneKey() string {
	if c.Status != CrewDone || c.StatusAt == nil {
		return ""
	}
	return c.StatusAt.UTC().Format(time.RFC3339) + "|" + c.Note
}
