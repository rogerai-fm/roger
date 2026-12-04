package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"rogerai.fm/roger/v7/internal/edge"
	"rogerai.fm/roger/v7/internal/edgereport"
)

// `roger edge report` (features/edge/report.feature): is this Edge healthy, what changed, and what
// needs a look. The figures and the words are internal/edgereport's; this file reads what the Edge
// already records and prints what that package says. The terminal panel and the web console read
// through edgeReportRead too, so the three cannot disagree.

// edgeReportRead is the report for the window ending now. It is a READ: nothing is written.
func edgeReportRead(window time.Duration, now time.Time) (edgereport.Report, error) {
	if err := edgeAuthorityOnly("the report is read on the authority"); err != nil {
		if !edgeEnrolledHere() {
			err = edgeNotEnrolledErr() // on no Edge at all, there is no authority to send them to
		}
		return edgereport.Report{}, err
	}
	in, err := edgeReportInput(now)
	if err != nil {
		// An Edge that cannot be read is not an empty Edge: no figure is given.
		return edgereport.Report{}, fmt.Errorf("the Edge's record could not be read: %w", err)
	}
	in.Window = window
	return edgereport.Build(in), nil
}

// edgeReportInput gathers what the report is built from: the fleet, who is dark, and the alert log.
func edgeReportInput(now time.Time) (edgereport.Input, error) {
	in := edgereport.Input{Now: now, Dark: map[string]bool{}}
	st, err := loadEdgeState()
	if err != nil {
		return in, err
	}
	if in.Nodes, err = st.list(); err != nil {
		return in, err
	}
	edgeAttachOwnHousehold(in.Nodes, now)
	hs, err := edge.FleetHealth(st.fleet, now)
	if err != nil {
		return in, err
	}
	for _, h := range hs {
		in.Dark[h.ID] = h.Dark
	}
	l := edgeAlertLog()
	if in.History, in.Skipped, err = l.History(); err != nil {
		return in, err
	}
	// The whole state log, not only the window: the report says how old the newest judgement is.
	if in.Samples, err = l.States(time.Time{}); err != nil {
		return in, err
	}
	in.Standing, err = l.StandingFrom(in.History, now)
	return in, err
}

func cmdEdgeReport(cfg config, args []string) error {
	leaf, _ := edgeLeaf("report")
	argv, err := parseEdgeArgv(leaf, args)
	if err != nil {
		return err
	}
	return edgeReportCommand(os.Stdout, argv, time.Now())
}

func edgeReportCommand(w io.Writer, argv edgeArgv, now time.Time) error {
	// The window is checked before anything is read.
	window, err := edgereport.ParseWindow(argv.flags["window"])
	if err != nil {
		return usagef("%v, not %q", err, argv.flags["window"])
	}
	r, err := edgeReportRead(window, now)
	if err != nil {
		return err
	}
	if argv.has("json") {
		return json.NewEncoder(w).Encode(r)
	}
	// Plain text always: the words carry every meaning, so a pipe and a terminal read the same.
	fmt.Fprintf(w, "ROGER EDGE REPORT · last %s\n", r.Window)
	for _, s := range r.Sections {
		fmt.Fprintf(w, "\n%s\n", s.Title)
		for _, l := range s.Lines {
			fmt.Fprintf(w, "  %s\n", l.Text)
		}
	}
	return nil
}
