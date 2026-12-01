package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/withworkspace/workspace/internal/mission"
	"github.com/withworkspace/workspace/internal/ops"
)

// missionMachine is a mission read as a machine, as ws mission machine
// prints it.
type missionMachine struct {
	Slug  string        `json:"slug"`
	Title string        `json:"title"`
	State mission.State `json:"state"`
	mission.Machine
}

func newMissionMachineCmd() *cobra.Command {
	var format string
	var problems bool
	cmd := &cobra.Command{
		Use:   "machine [mission...]",
		Short: "Read missions as machines: the route's phase, what's beside it, and what's wrong",
		Long: `Reads each mission named (every mission in play, with none named) as a
machine: the phase its route is in, how that waits (on you: ask, look or do;
on an agent; outside; or on ws, busy), what else is raised beside the route,
and what's wrong with it as one:

  nobody   its route is at a step with no one on it, and nothing asked
  masked   where its route stands is yours to move, and no headline says so
  overdue  an agent's or ws's turn ran past its time, and is still marked
  stale    a mark of ws's with no time it must be over by has stood too long
  drift    the phase a step's record keeps and what its headlines come to disagree

Nothing is changed: it's a read of what the mission's records already say.`,
		ValidArgsFunction: completeMissionSlugs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := loadOps()
			if err != nil {
				return err
			}
			store := missionStore(ctx)
			var ms []*mission.Mission
			if len(args) == 0 {
				if ms, err = store.InPlay(); err != nil {
					return err
				}
			}
			for _, a := range args {
				m, err := resolveMission(ctx, a)
				if err != nil {
					return err
				}
				ms = append(ms, m)
			}
			out := []missionMachine{}
			for _, v := range ops.BuildMissionViews(ctx.WS(), ctx.GitHub(), ms) {
				brief, _ := store.ReadBrief(v.M.Slug)
				events, _ := store.ReadLog(v.M.Slug, missionShowLogLimit)
				mc := mission.MachineOf(missionSnapshot(ctx, v, brief, events))
				if problems && !slices.ContainsFunc(mc.Problems, mission.Problem.Wrong) {
					continue
				}
				out = append(out, missionMachine{Slug: v.M.Slug, Title: v.M.Title, State: v.State, Machine: mc})
			}
			switch format {
			case "json":
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(out)
			case "":
				_, err := os.Stdout.WriteString(formatMachines(out, problems))
				return err
			default:
				return fmt.Errorf("unknown format %q (want json)", format)
			}
		},
	}
	cmd.Flags().StringVarP(&format, "format", "f", "", "output format: json")
	cmd.Flags().BoolVar(&problems, "problems", false, "only missions with something wrong")
	return cmd
}

// formatMachines is missions read as machines, in words: a mission's
// route, then what's beside it, then what's wrong with it.
func formatMachines(ms []missionMachine, problems bool) string {
	var b strings.Builder
	wrong := 0
	for _, m := range ms {
		fmt.Fprintf(&b, "%s [%s]\n", m.Slug, m.State)
		fmt.Fprintf(&b, "  route   %s\n", phaseLine(m.Route))
		if p := m.Kept; p != nil {
			fmt.Fprintf(&b, "  kept    %s\n", phaseLine(mission.Phase{Path: fmt.Sprintf("step %d: %s", m.Step, p.Name), Yield: p.Yield, Text: fmt.Sprintf("its %s phase, since %s", ordinal(p.Epoch), p.Since.Local().Format("2 Jan 15:04"))}))
		}
		for _, p := range m.Beside {
			fmt.Fprintf(&b, "  beside  %s\n", phaseLine(p))
		}
		for _, p := range m.Problems {
			mark := "·"
			if p.Wrong() {
				wrong++
				mark = "!"
			}
			fmt.Fprintf(&b, "  %s %-7s %s: %s\n", mark, p.Kind, p.Path, p.Text)
		}
	}
	switch {
	case len(ms) == 0 && problems:
		b.WriteString("Nothing wrong with any mission in play.\n")
	case len(ms) == 0:
		b.WriteString("No missions in play.\n")
	default:
		fmt.Fprintf(&b, "\n%d %s, %s wrong.\n", len(ms), plural(len(ms), "mission"), nothingOr(wrong, "thing"))
	}
	return b.String()
}

// phaseLine is a phase on a line: where, how it waits, and what it says.
func phaseLine(p mission.Phase) string {
	waits := string(p.Yield.Kind)
	if waits == "" {
		waits = "-"
	}
	if p.Yield.Who != "" && p.Yield.Kind != mission.YieldBusy {
		waits += " " + p.Yield.Who
	}
	return fmt.Sprintf("%-28s %-26s %s", p.Path, waits, clipLine(oneLine(p.Text), 100))
}

func nothingOr(n int, word string) string {
	if n == 0 {
		return "nothing"
	}
	return fmt.Sprintf("%d %s", n, plural(n, word))
}

// ordinal is n as first, second, third, or nth.
func ordinal(n int) string {
	switch n {
	case 1:
		return "first"
	case 2:
		return "second"
	case 3:
		return "third"
	}
	return fmt.Sprintf("%dth", n)
}
