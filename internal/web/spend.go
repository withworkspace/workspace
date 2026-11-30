package web

import (
	"net/http"
	"regexp"

	"github.com/withworkspace/workspace/internal/ops"
)

// What agents have spent (internal/spend), priced as it's read: a
// mission's, followed on its own topic as crew sessions are read every
// few minutes; a conversation's, read again as the conversation changes,
// since a turn's spending is kept as it ends; and the workspace's, by day.

// Spending is what the pages showing spending ask of the workspace.
type Spending interface {
	Spend(q ops.SpendQuery) (ops.Spending, error)
	// SpendStamp names where a mission's spending stands, cheaply.
	SpendStamp(slug string) string
}

// SpendInfo is what GET /api/spend serves: a mission's (?mission=), a
// conversation's (?mission= and ?conversation=, its id, the mission ""
// for the workspace's own), or with neither every mission's and the
// workspace's, by day, from ?since= (2006-01-02; the last 30 days unset).
type SpendInfo struct {
	ops.Spending
}

var spendDay = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// spend is GET /api/spend.
func (s *Server) spend(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sq := ops.SpendQuery{Mission: q.Get("mission"), Conversation: q.Get("conversation")}
	if !q.Has("mission") && !q.Has("conversation") {
		sq.All, sq.Since = true, q.Get("since")
		if sq.Since == "" {
			sq.Since = ops.SpendSince(s.now())
		} else if !spendDay.MatchString(sq.Since) {
			jsonError(w, http.StatusBadRequest, "since is a day: 2006-01-02")
			return
		}
	}
	info, err := s.App.Spend(sq)
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, SpendInfo{info})
}
