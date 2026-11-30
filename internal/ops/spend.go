package ops

import (
	"hash/fnv"
	"slices"
	"strconv"
	"time"

	"github.com/withworkspace/workspace/internal/harness"
	"github.com/withworkspace/workspace/internal/spend"
)

// What agents have spent, as pages show it (internal/spend keeps it): the
// ledger's tokens priced as they're read ([prices], else ws's list prices,
// else the harness's own figure), with what couldn't be priced, what's
// ws's estimate, and on a mission, the crew whose spending can't be
// counted at all.

// SpendLine is what was spent for one thing (a crew, the orchestrator, a
// conversation), on one step, through one harness on one model, and on
// one day where it's read by day.
type SpendLine struct {
	Mission string `json:"mission,omitempty"`
	// Kind is what it was for: crew, orchestrate, check, pr, conversation,
	// team, automation, lessons, eval.
	Kind    string `json:"kind"`
	Subject string `json:"subject,omitempty"`
	Step    int    `json:"step,omitempty"`
	Day     string `json:"day,omitempty"`
	Harness string `json:"harness"`
	Model   string `json:"model"`

	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheWrite int64 `json:"cacheWrite"`
	CacheRead  int64 `json:"cacheRead"`
	// Cost is in US dollars: null where it's not priced.
	Cost *float64 `json:"cost"`
	// Priced is where its price came from: set (yours or the team's),
	// list (ws's), harness (its own figure), or "" for none.
	Priced string `json:"priced,omitempty"`
	// Estimated: the harness didn't say, and it's ws's estimate.
	Estimated bool `json:"estimated,omitempty"`
}

// Spending is what was spent on something, line by line, and in all.
type Spending struct {
	Lines []SpendLine `json:"lines"`
	// Total is what the priced lines cost, in US dollars.
	Total float64 `json:"total"`
	// Unpriced are the models (harness/model) spent on that have no
	// price: their tokens are in the lines, not in Total.
	Unpriced []string `json:"unpriced,omitempty"`
	// Estimated is what of Total is ws's estimate.
	Estimated float64 `json:"estimated,omitempty"`
	// NotCounted are a mission's crew whose harness says nothing of what
	// they spend, where ws can't estimate it (a terminal it only sees).
	NotCounted []string `json:"notCounted,omitempty"`
}

// SpendQuery is what to read: a mission's ("" with neither set: the
// workspace's own), one conversation's, or with All every mission's and
// the workspace's, by day, from Since (2006-01-02) on.
type SpendQuery struct {
	Mission      string
	Conversation string
	All          bool
	Since        string
}

// Spend is what's been spent, as q says.
func (w *Workspace) Spend(q SpendQuery) (Spending, error) {
	sq := spend.Query{Mission: q.Mission, All: q.All, Since: q.Since, ByDay: q.All}
	if q.Conversation != "" {
		sq.Kind, sq.Subject = spend.Talk, q.Conversation
	}
	lines, err := spend.Read(w.Root(), sq)
	if err != nil {
		return Spending{}, err
	}
	out := priced(lines, spend.Prices(w.Config().Prices))
	if q.Mission != "" && q.Conversation == "" {
		if m, err := w.Missions.Load(q.Mission); err == nil {
			for _, c := range m.Crew {
				if c.Role == "" && !harness.CapsOf(c.Harness).Spends.Crew {
					out.NotCounted = append(out.NotCounted, c.ID)
				}
			}
		}
	}
	return out, nil
}

// priced is lines with their costs, and what they come to.
func priced(lines []spend.Line, prices spend.Prices) Spending {
	out := Spending{Lines: []SpendLine{}}
	for _, l := range lines {
		s := SpendLine{
			Mission: l.Mission, Kind: l.Kind, Subject: l.Subject, Step: l.Step, Day: l.Day,
			Harness: l.Harness, Model: l.Model, Estimated: l.Estimated,
			Input: l.Input, Output: l.Output, CacheWrite: l.CacheWrite, CacheRead: l.CacheRead,
		}
		if cost, from := prices.Cost(l); from != "" {
			s.Cost, s.Priced = &cost, from
			out.Total += cost
			if l.Estimated {
				out.Estimated += cost
			}
		} else if name := l.Harness + "/" + l.Model; !slices.Contains(out.Unpriced, name) {
			out.Unpriced = append(out.Unpriced, name)
		}
		out.Lines = append(out.Lines, s)
	}
	slices.Sort(out.Unpriced)
	return out
}

// SpendStamp names where what's spent on mission slug stands, cheaply
// (one read of the ledger): it moves as it does, and as prices do.
func (w *Workspace) SpendStamp(slug string) string {
	s, err := w.Spend(SpendQuery{Mission: slug})
	if err != nil {
		return "error: " + err.Error()
	}
	h := fnv.New64a()
	for _, l := range s.Lines {
		h.Write([]byte(l.Kind + l.Subject + strconv.Itoa(l.Step) + l.Model +
			strconv.FormatInt(l.Input+l.Output+l.CacheWrite+l.CacheRead, 10)))
	}
	h.Write([]byte(strconv.FormatFloat(s.Total, 'f', 6, 64)))
	return strconv.FormatUint(h.Sum64(), 16)
}

// SpendSince is the first day a workspace's spending is read from by
// default: the last 30 days.
func SpendSince(now time.Time) string {
	return now.UTC().AddDate(0, 0, -29).Format(time.DateOnly)
}
