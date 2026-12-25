package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/w4jnl/vink/internal/cli"
	"github.com/w4jnl/vink/internal/timefmt"
)

func newLsCmd(g *globals) *cobra.Command {
	f := &clientFlags{g: g}
	w := &wideFlags{}
	var tag, state string
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List monitors",
		Long:  "Lists the monitors the key reads: a project key its project's, an org key those of every project of its org, an instance admin key those of every org.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, _, _, p, err := f.connect(cmd)
			if err != nil {
				return err
			}
			r, q, err := w.resolve(cmd, c)
			if err != nil {
				return err
			}
			if tag != "" {
				q.Set("tag", tag)
			}
			if state != "" {
				q.Set("state", state)
			}
			q.Set("limit", "200")
			items, raw, err := listAll[monitor](cmd.Context(), c, withQuery(r.base()+"/monitors", q))
			if err != nil {
				return err
			}
			if f.asJSON {
				p.JSON(raw)
				return nil
			}
			if f.quiet {
				return nil
			}
			now := time.Now()
			rows := make([][]string, 0, len(items))
			for _, m := range items {
				next := "-"
				switch {
				case m.Paused:
					next = "paused"
				case m.ExpectedAt != nil:
					next = timefmt.In(*m.ExpectedAt, now)
				}
				row := []string{m.Slug, m.Kind, p.State(m.State), timefmt.Span(now.Sub(m.StateSince)), next, fmtTime(m.LastObsAt, now, timefmt.Ago), strings.Join(m.Tags, ",")}
				switch r.Kind {
				case reachOrg:
					row = append([]string{m.Project}, row...)
				case reachAdmin:
					row = append([]string{m.Org, m.Project}, row...)
				}
				rows = append(rows, row)
			}
			if len(rows) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no monitors")
				return nil
			}
			header := []string{"SLUG", "KIND", "STATE", "SINCE", "NEXT DUE", "LAST PING", "TAGS"}
			switch r.Kind {
			case reachOrg:
				header = append([]string{"PROJECT"}, header...)
			case reachAdmin:
				header = append([]string{"ORG", "PROJECT"}, header...)
			}
			p.Table(header, rows)
			return nil
		},
	}
	f.add(cmd, true)
	w.add(cmd)
	cmd.Flags().StringVar(&tag, "tag", "", "only monitors with this tag")
	cmd.Flags().StringVar(&state, "state", "", "only monitors in this state")
	return cmd
}

type event struct {
	At     time.Time `json:"at"`
	From   string    `json:"from"`
	To     string    `json:"to"`
	Reason string    `json:"reason"`
}

func newGetCmd(g *globals) *cobra.Command {
	f := &clientFlags{g: g}
	cmd := &cobra.Command{
		Use:   "get <slug>",
		Short: "Show a monitor and its last ten events",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, _, p, err := f.connect(cmd)
			if err != nil {
				return err
			}
			var m monitor
			raw, err := c.DoRaw(cmd.Context(), "GET", "/monitors/"+url.PathEscape(args[0]), nil, &m)
			if err != nil {
				return err
			}
			if f.asJSON {
				p.JSON(raw)
				return nil
			}
			if f.quiet {
				return nil
			}
			now := time.Now()
			since := timefmt.Span(now.Sub(m.StateSince))
			pairs := [][2]string{
				{"slug", m.Slug}, {"name", m.Name}, {"kind", m.Kind}, {"state", p.State(m.State) + " for " + since},
				{"schedule", m.schedule()}, {"tolerance", m.Tolerance}, {"grace", m.Grace}, {"timezone", m.Timezone},
				{"last ping", fmtTime(m.LastObsAt, now, timefmt.Ago)}, {"next due", fmtTime(m.ExpectedAt, now, timefmt.In)},
				{"tags", strings.Join(m.Tags, ", ")}, {"ping url", m.PingURL},
			}
			if m.Kind != "heartbeat" {
				pairs = [][2]string{
					{"slug", m.Slug}, {"name", m.Name}, {"kind", m.Kind}, {"state", p.State(m.State) + " for " + since},
					{"target", m.Target}, {"interval", m.Interval}, {"timeout", m.Timeout},
					{"last check", fmtTime(m.LastObsAt, now, timefmt.Ago)}, {"next check", fmtTime(m.NextDueAt, now, timefmt.In)},
					{"tags", strings.Join(m.Tags, ", ")},
				}
			}
			p.KV(pairs)
			var events pageOf[event]
			if err := c.Do(cmd.Context(), "GET", "/monitors/"+url.PathEscape(args[0])+"/events?limit=10", nil, &events); err != nil {
				return err
			}
			if len(events.Items) > 0 {
				fmt.Fprintln(cmd.OutOrStdout())
				rows := make([][]string, 0, len(events.Items))
				for _, e := range events.Items {
					rows = append(rows, []string{timefmt.Ago(e.At, now), e.From + " → " + p.State(e.To), e.Reason})
				}
				p.Table([]string{"WHEN", "CHANGE", "REASON"}, rows)
			}
			return nil
		},
	}
	f.add(cmd, true)
	return cmd
}

type observation struct {
	ID         string         `json:"id"`
	At         time.Time      `json:"at"`
	Signal     string         `json:"signal"`
	OK         bool           `json:"ok"`
	ExitCode   *int64         `json:"exit_code"`
	DurationMs *int64         `json:"duration_ms"`
	RemoteAddr string         `json:"remote_addr"`
	HasBody    bool           `json:"has_body"`
	Detail     map[string]any `json:"detail"`
}

func (o observation) text() string {
	s := o.Signal
	if o.Signal == "exit" && o.ExitCode != nil {
		s = "exit " + strconv.FormatInt(*o.ExitCode, 10)
	}
	if r, ok := o.Detail["reason"].(string); ok && r != "" {
		s += " · " + strings.ReplaceAll(r, "_", " ")
	}
	if msg, ok := o.Detail["msg"].(string); ok && msg != "" {
		s += " · " + msg
	}
	return s
}

// loggedObservation keeps the API's JSON beside what the table shows.
type loggedObservation struct {
	observation
	raw json.RawMessage
}

func (o *loggedObservation) UnmarshalJSON(b []byte) error {
	o.raw = append(json.RawMessage(nil), b...)
	return json.Unmarshal(b, &o.observation)
}

// followLogs polls every interval until ctx ends and hands show what is
// new, newest first. A poll the server could not answer is noted once and
// the next ones try again, from where the last good one ended; a user
// error, such as a monitor that is gone, ends it.
func followLogs(ctx context.Context, interval time.Duration, last time.Time, poll func(since time.Time) ([]loggedObservation, error), show func([]loggedObservation), note func(string)) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	failing := false
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		fresh, err := poll(last)
		var ee *cli.ExitError
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.As(err, &ee) && ee.Code == cli.ExitServer:
			if !failing {
				note(fmt.Sprintf("could not refresh at %s, trying again: %v", time.Now().Format("15:04:05"), err))
			}
			failing = true
			continue
		case err != nil:
			return err
		}
		failing = false
		if len(fresh) > 0 {
			show(fresh)
			last = fresh[0].At
		}
	}
}

func newLogsCmd(g *globals) *cobra.Command {
	f := &clientFlags{g: g}
	var n int
	var follow bool
	cmd := &cobra.Command{
		Use:   "logs <slug>",
		Short: "Show observations, newest first; --follow polls every 5s",
		Long:  "Shows a monitor's observations, newest first.\n\n--follow keeps polling every 5 seconds until interrupted and adds what is new below; when the server is away it says so and tries again. With --json it prints one observation per line, oldest first.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, _, p, err := f.connect(cmd)
			if err != nil {
				return err
			}
			base := "/monitors/" + url.PathEscape(args[0]) + "/observations"
			var page pageOf[loggedObservation]
			raw, err := c.DoRaw(cmd.Context(), "GET", base+"?limit="+strconv.Itoa(n), nil, &page)
			if err != nil {
				return err
			}
			if f.asJSON && !follow {
				p.JSON(raw)
				return nil
			}
			if f.quiet {
				return nil
			}
			print := func(items []loggedObservation, newestFirst bool) {
				if f.asJSON {
					for i := len(items) - 1; i >= 0; i-- {
						p.JSON(items[i].raw)
					}
					return
				}
				rows := make([][]string, 0, len(items))
				for _, o := range items {
					state := "down"
					switch {
					case o.OK:
						state = "up"
					case o.Signal == "start" || o.Signal == "log":
						state = "new"
					}
					right := ""
					if o.DurationMs != nil {
						right = timefmt.RunDuration(*o.DurationMs)
					} else if o.HasBody {
						right = "body"
					}
					rows = append(rows, []string{o.At.Local().Format("2006-01-02 15:04:05"), p.State(state), o.text(), right, o.RemoteAddr})
				}
				if !newestFirst {
					for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
						rows[i], rows[j] = rows[j], rows[i]
					}
				}
				p.Table(nil, rows)
			}
			print(page.Items, true)
			if !follow {
				return nil
			}
			last := time.Time{}
			if len(page.Items) > 0 {
				last = page.Items[0].At
			}
			return followLogs(cmd.Context(), 5*time.Second, last, func(since time.Time) ([]loggedObservation, error) {
				path := base + "?limit=200"
				if !since.IsZero() {
					path += "&since=" + url.QueryEscape(since.Add(time.Millisecond).Format(time.RFC3339Nano))
				}
				items, _, err := listAll[loggedObservation](cmd.Context(), c, path)
				return items, err
			}, func(items []loggedObservation) { print(items, false) }, func(note string) { fmt.Fprintln(cmd.ErrOrStderr(), "vink:", note) })
		},
	}
	f.add(cmd, true)
	cmd.Flags().IntVarP(&n, "lines", "n", 50, "how many observations")
	cmd.Flags().BoolVar(&follow, "follow", false, "keep polling for new observations")
	return cmd
}

// checkTimeout is how long vink check waits for its answer: the server
// gives one within 45 s, also when the target hangs, and an older server
// within 60.
const checkTimeout = 65 * time.Second

func newActionCmd(g *globals, use, short, verb string) *cobra.Command {
	f := &clientFlags{g: g}
	cmd := &cobra.Command{
		Use:   use + " <slug>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, _, _, err := f.connect(cmd)
			if err != nil {
				return err
			}
			if verb == "check" {
				c.HTTP.Timeout = checkTimeout
			}
			var m monitor
			_, status, err := c.DoStatus(cmd.Context(), "POST", "/monitors/"+url.PathEscape(args[0])+"/"+verb, nil, &m)
			if err != nil {
				return err
			}
			if verb == "check" && status == http.StatusAccepted {
				if !f.quiet {
					fmt.Fprintf(cmd.OutOrStdout(), "checking %s: still running; vink get %s shows the result\n", m.Slug, m.Slug)
				}
				return nil
			}
			if !f.quiet {
				fmt.Fprintf(cmd.OutOrStdout(), "%s %s: %s\n", map[string]string{"pause": "paused", "resume": "resumed", "check": "checked"}[verb], m.Slug, m.State)
			}
			return nil
		},
	}
	f.add(cmd, false)
	return cmd
}

func newAckCmd(g *globals) *cobra.Command {
	f := &clientFlags{g: g}
	var note string
	cmd := &cobra.Command{
		Use:   "ack <incident id>",
		Short: "Acknowledge an incident, which silences repeat notifications",
		Long: "Acknowledge an open incident, which silences repeat notifications.\n\n" +
			"--note also writes a line about it, at most 280 characters. Status pages\nthat list incidents show the note, so write it for their readers.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, _, _, err := f.connect(cmd)
			if err != nil {
				return err
			}
			var inc struct {
				ID      string `json:"id"`
				Monitor string `json:"monitor"`
			}
			if err := c.Do(cmd.Context(), "POST", "/incidents/"+url.PathEscape(args[0])+"/ack", nil, &inc); err != nil {
				return err
			}
			if cmd.Flags().Changed("note") {
				if err := c.Do(cmd.Context(), "PUT", "/incidents/"+url.PathEscape(args[0])+"/note", map[string]string{"note": note}, &inc); err != nil {
					return fmt.Errorf("acknowledged, but the note was not saved: %w", err)
				}
			}
			if !f.quiet {
				fmt.Fprintf(cmd.OutOrStdout(), "acknowledged incident %s (%s)\n", inc.ID, inc.Monitor)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&note, "note", "", "a line about the incident, shown on status pages that list it")
	f.add(cmd, false)
	return cmd
}

type statusPayload struct {
	Counts        map[string]int `json:"counts"`
	Total         int            `json:"total"`
	OpenIncidents []struct {
		ID       string    `json:"id"`
		Org      string    `json:"org"`
		Project  string    `json:"project"`
		Monitor  string    `json:"monitor"`
		OpenedAt time.Time `json:"opened_at"`
		AckedBy  string    `json:"acked_by"`
	} `json:"open_incidents"`
	OldestLate *time.Time        `json:"oldest_late_since"`
	Projects   []projectOverview `json:"projects"`
}

func newStatusCmd(g *globals) *cobra.Command {
	f := &clientFlags{g: g}
	w := &wideFlags{}
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Summary of what the key reads; exits 3 when any monitor is down",
		Long:  "Counts the monitors by state and lists the open incidents: of the project for a project key, across every project of the org for an org key, across every org for an instance admin key. vink projects breaks the counts down by project.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, _, _, p, err := f.connect(cmd)
			if err != nil {
				return err
			}
			r, q, err := w.resolve(cmd, c)
			if err != nil {
				return err
			}
			var st statusPayload
			raw, err := c.DoRaw(cmd.Context(), "GET", withQuery(r.base()+"/status", q), nil, &st)
			if err != nil {
				return err
			}
			down := st.Counts["down"] > 0
			if f.asJSON {
				p.JSON(raw)
			} else if !f.quiet {
				var parts []string
				if r.wide() {
					parts = append(parts, plural(len(st.Projects), "project", "projects"))
				}
				parts = append(parts, fmt.Sprintf("%d monitors", st.Total))
				for _, s := range []string{"up", "late", "down", "paused", "new"} {
					if n := st.Counts[s]; n > 0 {
						parts = append(parts, p.State(s)+" "+strconv.Itoa(n))
					}
				}
				fmt.Fprintln(cmd.OutOrStdout(), "[✓▁] vink  ·  "+strings.Join(parts, "  ·  "))
				now := time.Now()
				for _, inc := range st.OpenIncidents {
					acked := ""
					if inc.AckedBy != "" {
						acked = "  acked by " + inc.AckedBy
					}
					name := inc.Monitor
					if r.wide() {
						name = r.where(inc.Org, inc.Project) + "/" + inc.Monitor
					}
					fmt.Fprintf(cmd.OutOrStdout(), "  %s %s down for %s%s  (%s)\n", p.State("down"), name, timefmt.Span(now.Sub(inc.OpenedAt)), acked, inc.ID)
				}
			}
			if down {
				return &cli.ExitError{Code: cli.ExitDown, Err: fmt.Errorf("%d monitor(s) down", st.Counts["down"])}
			}
			return nil
		},
	}
	f.add(cmd, true)
	w.add(cmd)
	return cmd
}
