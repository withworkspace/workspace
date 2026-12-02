package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/withworkspace/workspace/internal/runs"
	"github.com/withworkspace/workspace/internal/store"
)

// unitsTime is how long ws unit waits on the daemon, which keeps the
// passes: past it the client is told nothing, and runs everything.
const unitsTime = 30 * time.Second

// ws unit is what a test runner's client asks ws through, from inside a
// task ws runs: which of its units have passed before with the same files
// (lookup), and to keep those that pass now (keep). It's JSON in and JSON
// out, so a client in any language is a process started and two pipes.

// unitsAnswer is what ws unit lookup and keep print.
type unitsAnswer[T any] struct {
	Units []T `json:"units"`
}

// unitsSaid is a run's units in a sentence, "" where it asked about none:
// "312 units: 300 reused, 12 run".
func unitsSaid(r runs.Run) string {
	if r.Units == nil || r.Units.Asked == 0 {
		return ""
	}
	units := "units"
	if r.Units.Asked == 1 {
		units = "unit"
	}
	return fmt.Sprintf("%d %s: %d reused, %d run", r.Units.Asked, units, r.Units.Reused, r.Units.Ran())
}

func newUnitCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unit",
		Short: "The units of a task (a test file, a test) that passed before: asked and kept by the tool that runs them",
		Long: `A unit is a part of a task's run that could pass by itself: a test file, a
test. The tool that runs them asks ws, through a client of its own, which
have passed before with the same files, leaves those out, and has the rest
kept as they pass. A pass in one capsule is one in every capsule where the
unit's files are the same.

ws unit says how many passes are kept. ws unit clear drops them all.

ws unit lookup and ws unit keep are what a client runs, inside a task ws
runs. The task is given WS_UNITS, and WS_UNITS_BIN, the ws to run them
with; without them there's nothing to ask, and the tool runs everything.
Both read JSON on stdin:

  {"salt": "<the client and runner, by version>",
   "files": ["src/a.ts", "src/a.test.ts"],
   "units": [{"id": "src/a.test.ts", "inputs": [0, 1]}]}

files are named once, by their paths from where the task runs, and a unit's
inputs are places in that list. lookup answers each unit's key and whether
a pass is kept under it:

  {"units": [{"id": "src/a.test.ts", "key": "3f9c…", "hit": true, "value": {…}}]}

keep takes the same, each unit with the key lookup gave and a value to be
given back on a hit, and keeps it if its files still come to that key. A
task asked for with --fresh has no hits, and its passes are kept.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := loadOps()
			if err != nil {
				return err
			}
			db, err := store.Open(w.WS().Root)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), unitsTime)
			defer cancel()
			n, err := runs.UnitsKept(ctx, db)
			if err != nil {
				return err
			}
			if n == 0 {
				fmt.Println("No unit's pass is kept. They're kept by a test runner's client, as its units pass in a task ws runs: ws unit --help says how.")
				return nil
			}
			kept := fmt.Sprintf("%d units' passes kept", n)
			if n == 1 {
				kept = "1 unit's pass kept"
			}
			fmt.Printf("%s. One not reused for %d days is dropped.\n", kept, int(runs.UnitsKeptFor.Hours()/24))
			return nil
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "lookup",
		Short: "Which of a run's units have passed before with the same files (JSON on stdin)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return unitsAsked(cmd, func(ctx context.Context, db *store.DB, r runs.Run, ask runs.UnitAsk) (any, error) {
				found, err := runs.LookUpUnits(ctx, db, r, ask, time.Now())
				return unitsAnswer[runs.UnitFound]{Units: found}, err
			})
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "keep",
		Short: "Keep the units of a run that have just passed (JSON on stdin)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return unitsAsked(cmd, func(ctx context.Context, db *store.DB, r runs.Run, ask runs.UnitAsk) (any, error) {
				kept, err := runs.KeepUnits(ctx, db, r, ask, time.Now())
				return unitsAnswer[runs.UnitKept]{Units: kept}, err
			})
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "clear",
		Short: "Drop every unit's pass, so each is run again",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := loadOps()
			if err != nil {
				return err
			}
			db, err := store.Open(w.WS().Root)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), unitsTime)
			defer cancel()
			n, err := runs.ClearUnits(ctx, db)
			if err != nil {
				return err
			}
			fmt.Printf("Dropped %d.\n", n)
			return nil
		},
	})
	return cmd
}

// unitsAsked reads what a client asks on stdin, answers it from the run
// it's asked from, and prints the answer as JSON. What goes wrong is one
// line on stderr and status 1: the client then runs everything.
func unitsAsked(cmd *cobra.Command, answer func(context.Context, *store.DB, runs.Run, runs.UnitAsk) (any, error)) error {
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	fail := func(err error) error {
		fmt.Fprintf(os.Stderr, "ws unit: %v\n", err)
		return &ExitCodeError{Code: 1}
	}
	at, run, err := runs.UnitsRun()
	if err != nil {
		return fail(err)
	}
	// The passes are the daemon's to keep: it's started if it's down.
	db, err := store.Open(at.Root)
	if err != nil {
		return fail(fmt.Errorf("the daemon, which keeps units' passes, couldn't be reached: %w", err))
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), unitsTime)
	defer cancel()
	in, err := io.ReadAll(cmd.InOrStdin())
	if err != nil {
		return fail(err)
	}
	var ask runs.UnitAsk
	if err := json.Unmarshal(in, &ask); err != nil {
		return fail(fmt.Errorf("what's asked isn't the JSON ws unit --help shows: %w", err))
	}
	out, err := answer(ctx, db, run, ask)
	if err != nil {
		return fail(err)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return fail(err)
	}
	_, err = cmd.OutOrStdout().Write(append(b, '\n'))
	return err
}
