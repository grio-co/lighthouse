package cmd

import (
	"strings"
	"time"

	log "github.com/sirupsen/logrus"

	t "github.com/grio-co/lighthouse/v2/pkg/types"
	"github.com/grio-co/lighthouse/v2/pkg/update"
)

// agentNotifier turns the report of a run into one notification.
type agentNotifier struct {
	t.Notifier
	last string
}

func newAgentNotifier(n t.Notifier) *agentNotifier { return &agentNotifier{Notifier: n} }

// Notify sends what an operator would want to know, and nothing when there is
// no such thing. Updates that are merely available are sent once, and again
// only when the list changes, so a frequent schedule doesn't repeat them.
func (n *agentNotifier) Notify(rep update.Report) {
	if len(n.GetNames()) == 0 {
		return
	}
	entries, urgent := agentEntries(rep)
	var text strings.Builder
	for _, e := range entries {
		text.WriteString(e.Message + "\n")
	}
	if text.String() == n.last && !urgent {
		return
	}
	n.last = text.String()
	if len(entries) == 0 {
		return
	}

	summary := &log.Entry{Logger: log.StandardLogger(), Time: time.Now(), Level: entries[0].Level,
		Message: "Lighthouse agent: " + rep.Summary()}
	for _, e := range entries {
		if e.Level < summary.Level {
			summary.Level = e.Level
		}
	}
	n.SendEntries(append([]*log.Entry{summary}, entries...))
}

// agentEntries lists the noteworthy results. They are urgent when something was
// changed or went wrong, as opposed to an update being available.
func agentEntries(rep update.Report) (entries []*log.Entry, urgent bool) {
	add := func(level log.Level, message string) {
		const max = 500
		message = strings.Join(strings.Fields(message), " ")
		if r := []rune(message); len(r) > max {
			message = string(r[:max]) + "..."
		}
		entries = append(entries, &log.Entry{
			Logger: log.StandardLogger(), Time: time.Now(), Level: level, Message: message})
	}

	for _, err := range rep.Errors {
		add(log.ErrorLevel, "Error: "+err.Error())
		urgent = true
	}
	for _, r := range rep.Results {
		level := log.InfoLevel
		switch r.Outcome {
		case update.UpToDate, update.Skipped:
			continue
		case update.Outdated:
		case update.Updated:
			urgent = true
		default:
			level, urgent = log.ErrorLevel, true
		}
		add(level, "- "+targetLabel(r)+": "+string(r.Outcome)+": "+r.Detail)
	}
	for _, r := range rep.RebootPending() {
		add(log.WarnLevel, "- "+targetLabel(r)+": reboot required, not performed")
	}
	return entries, urgent
}
