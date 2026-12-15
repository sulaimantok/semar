// Package labcheck runs read-only verification checks against OpenStack and
// Proxmox VE labs (or in-process fakes) prior to tagging a release.
package labcheck

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// Status represents the outcome of a check or verification report.
type Status string

const (
	StatusPass Status = "pass"
	StatusFail Status = "fail"
	StatusSkip Status = "skip"
)

// CheckResult records one read-only verification step without secrets.
type CheckResult struct {
	ID       string         `json:"id"`
	Provider string         `json:"provider"`
	Spike    string         `json:"spike,omitempty"`
	Name     string         `json:"name"`
	Status   Status         `json:"status"`
	Duration string         `json:"duration"`
	Summary  string         `json:"summary"`
	Details  map[string]any `json:"details,omitempty"`
	Error    string         `json:"error,omitempty"`
}

// SummaryCounts aggregates check outcomes across a report.
type SummaryCounts struct {
	Total   int `json:"total"`
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
}

// Report is the structured output emitted by Run.
type Report struct {
	StartedAt  time.Time     `json:"startedAt"`
	FinishedAt time.Time     `json:"finishedAt"`
	Duration   string        `json:"duration"`
	Status     Status        `json:"status"`
	Summary    SummaryCounts `json:"summary"`
	Checks     []CheckResult `json:"checks"`
}

// finalize computes Summary and overall Status from Checks.
func (r *Report) finalize(redactor *Redactor) {
	r.Duration = r.FinishedAt.Sub(r.StartedAt).Round(time.Millisecond).String()
	var s SummaryCounts
	for i := range r.Checks {
		c := &r.Checks[i]
		if redactor != nil {
			c.Summary = redactor.Scrub(c.Summary)
			c.Error = redactor.Scrub(c.Error)
		}
		s.Total++
		switch c.Status {
		case StatusPass:
			s.Passed++
		case StatusFail:
			s.Failed++
		case StatusSkip:
			s.Skipped++
		}
	}
	r.Summary = s
	switch {
	case s.Failed > 0:
		r.Status = StatusFail
	case s.Passed > 0:
		r.Status = StatusPass
	default:
		r.Status = StatusSkip
	}
}

// WriteHuman writes a concise, readable summary of r to w.
func WriteHuman(w io.Writer, r Report) error {
	if _, err := fmt.Fprintf(w, "SEMAR Lab Verification (%s, duration %s)\n", strings.ToUpper(string(r.Status)), r.Duration); err != nil {
		return err
	}
	for _, c := range r.Checks {
		tag := strings.ToUpper(string(c.Status))
		spike := ""
		if c.Spike != "" {
			spike = " [" + c.Spike + "]"
		}
		if _, err := fmt.Fprintf(w, "[%s]%s %s (%s): %s\n", tag, spike, c.ID, c.Duration, c.Summary); err != nil {
			return err
		}
		if len(c.Details) > 0 {
			keys := make([]string, 0, len(c.Details))
			for k := range c.Details {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				parts = append(parts, fmt.Sprintf("%s=%v", k, c.Details[k]))
			}
			if _, err := fmt.Fprintf(w, "  details: %s\n", strings.Join(parts, " ")); err != nil {
				return err
			}
		}
		if c.Error != "" {
			if _, err := fmt.Fprintf(w, "  error: %s\n", c.Error); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintf(w, "Summary: %d total, %d passed, %d failed, %d skipped\n",
		r.Summary.Total, r.Summary.Passed, r.Summary.Failed, r.Summary.Skipped)
	return err
}

// WriteJSON encodes r as indented JSON to w.
func WriteJSON(w io.Writer, r Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}
