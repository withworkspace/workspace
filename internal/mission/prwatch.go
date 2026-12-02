package mission

import (
	"fmt"
	"time"
)

// A capsule's PR changes outside ws: checks go red, a reviewer asks for
// changes, it merges. Whoever watches GitHub (the deck, the daemon)
// records what it last saw of each capsule's PR, and a change since is
// logged once and, when someone has to act on it, handed to the
// orchestrator. Whoever sees it first wins: SeePR compares and records
// under the mission's lock.

// SeenPR is what was last seen of a capsule's PR.
type SeenPR struct {
	Number int  `toml:"number" json:"number"`
	Merged bool `toml:"merged,omitempty" json:"merged,omitempty"`
	// Closed: closed without merging.
	Closed bool   `toml:"closed,omitempty" json:"closed,omitempty"`
	Draft  bool   `toml:"draft,omitempty" json:"draft,omitempty"`
	Review string `toml:"review,omitempty" json:"review,omitempty"` // GitHub's review decision
	Checks string `toml:"checks,omitempty" json:"checks,omitempty"` // failure, pending, success
	// Conflict: it doesn't merge cleanly onto its base.
	Conflict bool `toml:"conflict,omitempty" json:"conflict,omitempty"`
	// Blocked: its base branch's rules don't let it merge yet.
	Blocked bool `toml:"blocked,omitempty" json:"blocked,omitempty"`
	// Unknown: GitHub is still working out whether it merges cleanly.
	Unknown bool `toml:"unknown,omitempty" json:"unknown,omitempty"`
	// Queued: it's in its base branch's merge queue.
	Queued bool `toml:"queued,omitempty" json:"queued,omitempty"`
	// Asked: GitHub has said how it stands since ws opened it. Until it
	// has, no review and no checks is nothing known; once it has, it's a
	// pull request that needs neither.
	Asked bool `toml:"asked,omitempty" json:"asked,omitempty"`
	// Head is its head commit, and HeadAt when ws first saw it there (or
	// opened it, its head not yet seen): "" for one that was there before
	// ws looked, which is taken as long since.
	Head   string `toml:"head,omitempty" json:"head,omitempty"`
	HeadAt string `toml:"head_at,omitempty" json:"headAt,omitempty"`
	// Unlisted: it has no checks, and its head is newer than GitHub takes
	// to list them (ChecksListedWithin). That's nothing known of its
	// checks yet, not a pull request with none.
	Unlisted bool `toml:"unlisted,omitempty" json:"unlisted,omitempty"`
	// Said is when the latest thing someone else said on it was, as far
	// as ws has read what's said (at an Open Pull Request step): what's
	// said after it is news.
	Said string `toml:"said,omitempty" json:"said,omitempty"`
}

// ChecksListedWithin is how long after a pull request gets a head commit
// its having no checks says nothing: GitHub lists a commit's checks a few
// seconds after it's pushed (5 to 7, measured, for Actions), and until it
// has, one whose checks are about to run reads the same as one with none.
const ChecksListedWithin = time.Minute

// OpenedPR is what's seen of a pull request ws has just opened, at at:
// its number, and that its head is new.
func OpenedPR(number int, draft bool, at time.Time) SeenPR {
	return SeenPR{Number: number, Draft: draft, HeadAt: at.UTC().Format(time.RFC3339)}
}

// WithHead is a sighting of an open or merged pull request (now) with
// what it says of its head commit, after what was seen before (prev, nil
// for nothing): the head, since when ws has known it there, and whether
// it's too new for no checks to mean none (Unlisted, of one that's open).
func (now SeenPR) WithHead(prev *SeenPR, head string, open bool, at time.Time) SeenPR {
	now.Head = head
	switch {
	case prev == nil || prev.Number != now.Number:
		// One ws is seeing for the first time: its head was there before.
	case prev.Head == head || prev.Head == "":
		// The head it had, or the first seen of one ws opened.
		now.HeadAt = prev.HeadAt
	default:
		now.HeadAt = at.UTC().Format(time.RFC3339)
	}
	since, err := time.Parse(time.RFC3339, now.HeadAt)
	now.Unlisted = open && now.Checks == "" && err == nil && at.Sub(since) < ChecksListedWithin
	return now
}

// ChecksUnlisted is whether a pull request (number, at head) that GitHub
// lists no checks for is too new for that to mean it has none, going by
// what was last seen of it: as seen, at the head seen, and so of a head
// that's moved since, or that ws opened and hasn't seen yet.
func (p *SeenPR) ChecksUnlisted(number int, head string) bool {
	if p == nil || p.Number != number {
		return false
	}
	if p.Head == head {
		return p.Unlisted
	}
	return p.Head != "" || p.HeadAt != ""
}

// SetMerging marks a capsule's (repo/name) pull request as being merged
// by ws until until, or with a zero until, as no longer being.
func (s Store) SetMerging(slug, capsule string, until time.Time) error {
	_, err := s.Update(slug, func(m *Mission) error {
		for i := range m.Capsules {
			c := &m.Capsules[i]
			if c.Repo+"/"+c.Name != capsule {
				continue
			}
			c.Merging = nil
			if !until.IsZero() {
				c.Merging = &until
			}
		}
		return nil
	})
	return err
}

// SeePR records what's now seen of a capsule's (repo/name) PR. It returns
// what was seen before (nil the first time) and whether anything changed.
func (s Store) SeePR(slug, capsule string, now SeenPR) (*SeenPR, bool, error) {
	var prev *SeenPR
	changed := false
	_, err := s.Update(slug, func(m *Mission) error {
		for i := range m.Capsules {
			c := &m.Capsules[i]
			if c.Repo+"/"+c.Name != capsule {
				continue
			}
			prev = c.SeenPR
			if prev == nil || *prev != now {
				seen := now
				c.SeenPR, changed = &seen, true
			}
		}
		return nil
	})
	return prev, changed, err
}

// What happened to a PR, as an event's kind (Event.What).
const (
	PREventMerged         = "merged"
	PREventClosed         = "closed"
	PREventChecksFailed   = "checks-failed"
	PREventChecksPassed   = "checks-passed"
	PREventConflict       = "conflict"
	PREventChangesAsked   = "changes-requested"
	PREventApproved       = "approved"
	PREventMarkedReady    = "ready"
	PREventQueued         = "queued"   // it joined its base's merge queue
	PREventUnqueued       = "unqueued" // it left it, still open
	PREventSaid           = "said"
	PREventOpened         = "opened"       // opened through ws
	PREventMarkedReadyBy  = "marked-ready" // ws marked it ready, at its step
	PREventReplied        = "replied"      // a reply was posted on it, from the mission
	PREventReplyDrafted   = "reply-drafted"
	PREventReplyDismissed = "reply-dismissed"
)

// PREvent is something that happened to a PR: its kind, in words for the
// log, and whether someone has to act on it.
type PREvent struct {
	What, Text string
	Act        bool
}

// PRChanges says what happened to a PR between two sightings, each in
// words for the log, and whether someone has to act on it: checks gone
// red, a conflict, a review asking for changes, a merge, closing it,
// joining its base's merge queue or leaving it unmerged. A
// first sighting isn't a change; nor is anything about a PR that's merged
// or closed but that.
func PRChanges(ref string, prev *SeenPR, now SeenPR) []PREvent {
	if prev == nil || prev.Number != now.Number {
		return nil
	}
	switch {
	case now.Merged && !prev.Merged:
		return []PREvent{{PREventMerged, ref + " merged", true}}
	case now.Closed && !prev.Closed:
		return []PREvent{{PREventClosed, ref + " closed without merging", true}}
	case now.Merged || now.Closed:
		return nil
	}
	var out []PREvent
	if now.Checks == "failure" && prev.Checks != "failure" {
		out = append(out, PREvent{PREventChecksFailed, ref + ": checks failing", true})
	}
	if now.Checks == "success" && prev.Checks != "success" {
		out = append(out, PREvent{PREventChecksPassed, ref + ": checks passed", false})
	}
	if now.Conflict && !prev.Conflict {
		out = append(out, PREvent{PREventConflict, ref + " has merge conflicts", true})
	}
	if now.Review == "CHANGES_REQUESTED" && prev.Review != "CHANGES_REQUESTED" {
		out = append(out, PREvent{PREventChangesAsked, ref + ": changes requested", true})
	}
	if now.Review == "APPROVED" && prev.Review != "APPROVED" {
		out = append(out, PREvent{PREventApproved, ref + " was approved", false})
	}
	if prev.Draft && !now.Draft {
		out = append(out, PREvent{PREventMarkedReady, ref + " marked ready for review", false})
	}
	if now.Queued && !prev.Queued {
		out = append(out, PREvent{PREventQueued, ref + " joined the merge queue", false})
	}
	if prev.Queued && !now.Queued {
		// Why is said to you where it's known (a notification): its own
		// checks needn't have changed for the queue's to have failed.
		out = append(out, PREvent{PREventUnqueued, ref + " left the merge queue without merging", false})
	}
	return out
}

// PRChange is the first of PRChanges, as one change: its words, and
// whether someone has to act on any of them.
func PRChange(ref string, prev *SeenPR, now SeenPR) (text string, act bool) {
	events := PRChanges(ref, prev, now)
	if len(events) == 0 {
		return "", false
	}
	for _, e := range events {
		act = act || e.Act
	}
	return events[0].Text, act
}

// CrewAt says whether crew are at work in a capsule (repo/name): running,
// and not handed back. A change to its PR is theirs to deal with.
func (m *Mission) CrewAt(capsule string) bool {
	for _, c := range m.Crew {
		if c.Capsule == capsule && c.Role == "" && c.Ended == nil && !c.HandedBack(m) {
			return true
		}
	}
	return false
}

// String is how a sighting reads in the log.
func (p SeenPR) String() string {
	s := fmt.Sprintf("#%d", p.Number)
	if p.Merged {
		return s + " merged"
	}
	if p.Review != "" {
		s += " " + p.Review
	}
	if p.Checks != "" {
		s += ", checks " + p.Checks
	}
	if p.Blocked {
		s += ", blocked"
	}
	if p.Queued {
		s += ", in the merge queue"
	}
	return s
}
