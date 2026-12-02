package github

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A branch can have a merge queue: a pull request for it isn't merged
// when you say, but added to the queue, which merges it in its turn once
// its checks pass on what the branch will be with it (and those ahead of
// it), by the queue's own method. One whose checks fail there is taken
// out of the queue, still open.
//
// VERIFIED (github.com, 2026-12-02, on public repos with a queue):
//   - a pull request for such a branch says isMergeQueueEnabled, and one
//     that's ready reads as any ready one does (mergeStateStatus CLEAN,
//     apache/arrow-rs); it isn't BLOCKED for having to go through the
//     queue.
//   - one in the queue is still OPEN, with isInMergeQueue and a
//     mergeQueueEntry (position counted from 1; state AWAITING_CHECKS),
//     and both mergeable and mergeStateStatus UNKNOWN for as long as
//     it's there (elastic/kibana): what they say of it means nothing
//     till it's out.
//   - one left to merge once it's ready has an autoMergeRequest though
//     the repo has auto-merge off (bevyengine/bevy).
//   - a RemovedFromMergeQueueEvent's reason is "merged" for one the queue
//     merged, "failed_checks" for one whose checks failed there
//     (apache/arrow-rs). Other reasons weren't seen.
//
// gh's own --json fields have none of this (gh 2.103), so it's asked for
// through GraphQL, beside what gh lists.

// QueueEntry is a pull request's place in its base branch's merge queue.
type QueueEntry struct {
	// Position is its place in line: 1 merges next.
	Position int `json:"position,omitempty"`
	// State is GitHub's: QUEUED, AWAITING_CHECKS, MERGEABLE, UNMERGEABLE
	// or LOCKED.
	State string `json:"state,omitempty"`
	// EstimatedTimeToMerge is GitHub's guess at how long till it merges,
	// in seconds; 0 where it has none.
	EstimatedTimeToMerge int    `json:"estimatedTimeToMerge,omitempty"`
	EnqueuedAt           string `json:"enqueuedAt,omitempty"`
}

// Place is its place in line, in words to follow "is in the merge
// queue": ", next to merge", ", 3rd in line", or nothing where it isn't
// known (or it's in none).
func (q *QueueEntry) Place() string {
	switch {
	case q == nil || q.Position <= 0:
		return ""
	case q.Position == 1:
		return ", next to merge"
	}
	return ", " + ordinal(q.Position) + " in line"
}

func ordinal(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return fmt.Sprintf("%d%s", n, suffix)
}

// queueFields is what's asked of a pull request about its merge queue.
const queueFields = `number isMergeQueueEnabled isInMergeQueue mergeQueueEntry { position state estimatedTimeToMerge enqueuedAt }`

// queueOf is what a pull request says of its merge queue.
type queueOf struct {
	Number  int         `json:"number"`
	Enabled bool        `json:"isMergeQueueEnabled"`
	Queued  bool        `json:"isInMergeQueue"`
	Entry   *QueueEntry `json:"mergeQueueEntry"`
}

func (q queueOf) put(pr *PR) {
	pr.QueueEnabled, pr.Queued, pr.Queue = q.Enabled, q.Queued, nil
	if q.Queued {
		pr.Queue = q.Entry
	}
}

// withQueues says of each of a repo's open pull requests (as gh listed
// them: its newest) whether its base has a merge queue and whether it's
// in it. Where GitHub can't be asked, they're left saying neither, as a
// repo with no queue would: the list is still the list.
func withQueues(org, repo string, prs []PR) {
	if len(prs) == 0 {
		return
	}
	stdOut, _, err := ghExec("api", "graphql", "-f", "owner="+org, "-f", "repo="+repo, "-f", `query=query($owner: String!, $repo: String!) {
  repository(owner: $owner, name: $repo) {
    pullRequests(states: OPEN, first: 100, orderBy: {field: CREATED_AT, direction: DESC}) { nodes { `+queueFields+` } }
  }
}`)
	if err != nil {
		return
	}
	var r struct {
		Data struct {
			Repository struct {
				PullRequests struct {
					Nodes []queueOf `json:"nodes"`
				} `json:"pullRequests"`
			} `json:"repository"`
		} `json:"data"`
	}
	if json.Unmarshal(stdOut.Bytes(), &r) != nil {
		return
	}
	for _, q := range r.Data.Repository.PullRequests.Nodes {
		if i := slices.IndexFunc(prs, func(p PR) bool { return p.Number == q.Number }); i >= 0 {
			q.put(&prs[i])
		}
	}
}

// withQueue says the same of one pull request.
func withQueue(org, repo string, pr *PR) {
	stdOut, _, err := ghExec("api", "graphql", "-f", "owner="+org, "-f", "repo="+repo, "-F", "number="+strconv.Itoa(pr.Number), "-f", `query=query($owner: String!, $repo: String!, $number: Int!) {
  repository(owner: $owner, name: $repo) { pullRequest(number: $number) { `+queueFields+` } }
}`)
	if err != nil {
		return
	}
	var r struct {
		Data struct {
			Repository struct {
				PullRequest *queueOf `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	if json.Unmarshal(stdOut.Bytes(), &r) == nil && r.Data.Repository.PullRequest != nil {
		r.Data.Repository.PullRequest.put(pr)
	}
}

// LeaveQueue takes a pull request out of its base branch's merge queue:
// it's open still, and not merging.
//
// VERIFIED (docs.github.com/en/graphql/reference/pulls, 2026-12-02):
// dequeuePullRequest takes id, "the ID of the pull request to be
// dequeued". Read there, not tried on GitHub.
func LeaveQueue(org, repo string, number int) error {
	id, err := prNodeID(org, repo, number)
	if err != nil {
		return err
	}
	stdOut, stdErr, err := ghExec("api", "graphql", "-f", "pr="+id, "-f", `query=mutation($pr: ID!) {
  dequeuePullRequest(input: {id: $pr}) { clientMutationId }
}`)
	if err == nil {
		err = graphQLError(stdOut.Bytes())
	}
	if err != nil {
		return fmt.Errorf("could not remove %s#%d from the merge queue: %s", repo, number, ghError(stdOut.Bytes(), stdErr.String(), err))
	}
	return nil
}

// QueueExit is a pull request leaving its merge queue: GitHub's reason
// (merged, failed_checks, and others it doesn't list), and the login of
// who took it out, "" where GitHub did.
type QueueExit struct {
	Reason string `json:"reason,omitempty"`
	By     string `json:"by,omitempty"`
}

// Why is the reason in words, to follow "left the merge queue without
// merging: "; "" where GitHub gave none.
func (e QueueExit) Why() string {
	switch e.Reason {
	case "":
		return ""
	case "failed_checks":
		return "checks failed in the queue"
	}
	return strings.ToLower(strings.ReplaceAll(e.Reason, "_", " "))
}

// QueueLeft is how a pull request last left its merge queue; nothing
// where it never has.
//
// VERIFIED (the same page): a pull request's timelineItems of type
// REMOVED_FROM_MERGE_QUEUE_EVENT are RemovedFromMergeQueueEvents, each
// with its reason and actor. That the actor is whoever took it out by
// hand is read from the docs, not seen.
func QueueLeft(org, repo string, number int) (QueueExit, error) {
	stdOut, stdErr, err := ghExec("api", "graphql", "-f", "owner="+org, "-f", "repo="+repo, "-F", "number="+strconv.Itoa(number), "-f", `query=query($owner: String!, $repo: String!, $number: Int!) {
  repository(owner: $owner, name: $repo) { pullRequest(number: $number) {
    timelineItems(last: 1, itemTypes: [REMOVED_FROM_MERGE_QUEUE_EVENT]) { nodes { ... on RemovedFromMergeQueueEvent { reason actor { __typename login } } } }
  } }
}`)
	if err == nil {
		err = graphQLError(stdOut.Bytes())
	}
	if err != nil {
		return QueueExit{}, fmt.Errorf("could not read why %s#%d left the merge queue: %s", repo, number, ghError(stdOut.Bytes(), stdErr.String(), err))
	}
	return parseQueueLeft(stdOut.Bytes())
}

func parseQueueLeft(data []byte) (QueueExit, error) {
	var r struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					TimelineItems struct {
						Nodes []struct {
							Reason string `json:"reason"`
							Actor  *struct {
								Type  string `json:"__typename"`
								Login string `json:"login"`
							} `json:"actor"`
						} `json:"nodes"`
					} `json:"timelineItems"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return QueueExit{}, fmt.Errorf("could not read why it left the merge queue: %w", err)
	}
	nodes := r.Data.Repository.PullRequest.TimelineItems.Nodes
	if len(nodes) == 0 {
		return QueueExit{}, nil
	}
	last := nodes[len(nodes)-1]
	out := QueueExit{Reason: last.Reason}
	// A bot's the queue's own doing (github-merge-queue), not someone's.
	if last.Actor != nil && last.Actor.Type != "Bot" {
		out.By = last.Actor.Login
	}
	return out, nil
}

func (LiveClient) LeaveQueue(org, repo string, number int) error {
	return LeaveQueue(org, repo, number)
}
func (LiveClient) QueueLeft(org, repo string, number int) (QueueExit, error) {
	return QueueLeft(org, repo, number)
}

// The fixture's merge queue has nothing running it: a pull request whose
// base has one (isMergeQueueEnabled, in the fixture's file) is added to
// it when it's merged, and stays there, reading as GitHub has one read
// (mergeable and mergeStateStatus unknown), till it's taken out.

// fixtureEnqueue puts a fixture's open pull request at the end of its
// repo's queue.
func fixtureEnqueue(r *FixtureRepo, i int, at string) {
	ahead := 0
	for _, p := range r.PRs {
		if p.Queued {
			ahead++
		}
	}
	pr := &r.PRs[i]
	pr.Queued, pr.Queue = true, &QueueEntry{Position: ahead + 1, State: "AWAITING_CHECKS", EnqueuedAt: at}
	pr.Mergeable, pr.MergeState, pr.AutoMergeRequest, pr.UpdatedAt = "UNKNOWN", "UNKNOWN", nil, at
}

// LeaveQueue takes the fixture's pull request out of its queue, by you:
// those behind it move up.
func (c FixtureClient) LeaveQueue(org, repo string, number int) error {
	at := c.now().UTC().Format(time.RFC3339)
	return c.change(func(f *Fixture) error {
		r := f.Repos[repo]
		if r == nil {
			return fmt.Errorf("no open PR #%d in %s/%s", number, org, repo)
		}
		i := slices.IndexFunc(r.PRs, func(p PR) bool { return p.Number == number })
		if i < 0 || !r.PRs[i].Queued {
			return fmt.Errorf("could not remove %s#%d from the merge queue: not in the queue", repo, number)
		}
		was := 0
		if q := r.PRs[i].Queue; q != nil {
			was = q.Position
		}
		pr := &r.PRs[i]
		pr.Queued, pr.Queue, pr.Mergeable, pr.MergeState, pr.UpdatedAt = false, nil, "MERGEABLE", "CLEAN", at
		for j := range r.PRs {
			if q := r.PRs[j].Queue; q != nil && was > 0 && q.Position > was {
				q.Position--
			}
		}
		if r.QueueLeft == nil {
			r.QueueLeft = map[string]QueueExit{}
		}
		r.QueueLeft[strconv.Itoa(number)] = QueueExit{By: f.Viewer}
		return nil
	})
}

func (c FixtureClient) QueueLeft(org, repo string, number int) (QueueExit, error) {
	_, r, err := c.repo(repo)
	if err != nil {
		return QueueExit{}, err
	}
	return r.QueueLeft[strconv.Itoa(number)], nil
}
