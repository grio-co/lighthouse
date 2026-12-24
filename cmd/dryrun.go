package cmd

import (
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/grio-co/lighthouse/v2/internal/actions"
	"github.com/grio-co/lighthouse/v2/pkg/container"
	t "github.com/grio-co/lighthouse/v2/pkg/types"
	"github.com/grio-co/lighthouse/v2/pkg/window"
)

// dryRun prints what an update run would do now.
func dryRun(out io.Writer, client container.Client, params t.UpdateParams, windows window.Windows) error {
	plan, err := actions.Plan(client, params)
	if err != nil {
		return err
	}

	count := map[actions.Action]int{}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "CONTAINER\tIMAGE\tACTION\tDETAIL")
	for _, p := range plan {
		count[p.Action]++
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", p.Name, p.Image, p.Action, oneLine(p.Detail))
	}
	if err := w.Flush(); err != nil {
		return err
	}

	fmt.Fprintf(out, "\n%d checked, %d to update, %d to restart", len(plan),
		count[actions.ActionUpdate], count[actions.ActionRestart])
	for _, a := range []actions.Action{actions.ActionNotify, actions.ActionSkip, actions.ActionUnknown} {
		if count[a] > 0 {
			fmt.Fprintf(out, ", %d %s", count[a], a)
		}
	}
	fmt.Fprintln(out, "\nDry run: nothing was changed or downloaded.")
	if reason := windows.Closed(time.Now()); reason != "" {
		fmt.Fprintf(out, "Updates would wait now: %s.\n", reason)
	}
	return nil
}
