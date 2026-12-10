package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/w4jnl/vink/internal/cli"
	"github.com/w4jnl/vink/internal/timefmt"
)

// uptimeView is one status view, as GET …/uptime returns it.
type uptimeView struct {
	Org         string `json:"org"`
	Project     string `json:"project"`
	Page        string `json:"page"`
	Title       string `json:"title"`
	State       string `json:"state"`
	Down        int    `json:"down"`
	Late        int    `json:"late"`
	Maintenance bool   `json:"maintenance"`
	Days        int    `json:"days"`
	Timezone    string `json:"timezone"`
	Groups      []struct {
		Name     string `json:"name"`
		Monitors []struct {
			Project string   `json:"project"`
			Slug    string   `json:"slug"`
			Name    string   `json:"name"`
			State   string   `json:"state"`
			Uptime  string   `json:"uptime"`
			Days    []string `json:"days"`
		} `json:"monitors"`
	} `json:"groups"`
	OpenIncidents []uptimeIncident `json:"open_incidents"`
	PastIncidents []uptimeIncident `json:"past_incidents"`
	PastMore      int              `json:"past_more"`
	GeneratedAt   time.Time        `json:"generated_at"`
}

type uptimeIncident struct {
	ID          string     `json:"id"`
	Project     string     `json:"project"`
	Monitor     string     `json:"monitor"`
	MonitorName string     `json:"monitor_name"`
	OpenedAt    time.Time  `json:"opened_at"`
	ResolvedAt  *time.Time `json:"resolved_at"`
	AckedBy     string     `json:"acked_by"`
	Note        string     `json:"note"`
}

func newUptimeCmd(g *globals) *cobra.Command {
	f := &clientFlags{g: g}
	w := &wideFlags{}
	var (
		days, width, past int
		tags              []string
		watch             bool
		interval          time.Duration
	)
	cmd := &cobra.Command{
		Use:   "uptime [status page]",
		Short: "A status page in the terminal: each monitor's last 90 days and the incidents",
		Long: "Draws each monitor's state per day as a bar, with its share of time up, then the open and the past incidents.\n\n" +
			"Without an argument it covers what the key reads: a project key its project, grouped by tag; an org key every project of its org, grouped by project; an instance admin key every org. --project, --org and --tag narrow it.\n\n" +
			"With a status page's slug it is that page, with the page's own projects, tags, grouping and incidents. vink pages lists the slugs.\n\n" +
			"--watch keeps the view on screen and refreshes it every --interval until interrupted; a refresh that fails says so under the last view and the next one tries again.\n\n" +
			"The bar draws a day a cell where the terminal is wide enough, and folds two or more days into a cell where it is not; the worst state in a cell shows.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if days != 7 && days != 30 && days != 90 {
				return cli.UserError("--days is 7, 30 or 90")
			}
			if cmd.Flags().Changed("past") {
				fmt.Fprintln(cmd.ErrOrStderr(), "vink: --past is now --past-incidents")
			}
			if watch && f.asJSON {
				return cli.UserError("--watch draws the view; leave out --json")
			}
			if watch && interval < time.Second {
				return cli.UserError("--interval is at least 1s")
			}
			if len(args) == 1 && (len(tags) > 0 || w.org != "" || w.project != "") {
				return cli.UserError("a status page shows what it is set to show; leave out --tag, --project and --org")
			}
			c, _, _, p, err := f.connect(cmd)
			if err != nil {
				return err
			}
			r, q, err := w.resolve(cmd, c)
			if err != nil {
				return err
			}
			q.Set("days", strconv.Itoa(days))
			for _, t := range tags {
				q.Add("tag", t)
			}
			if len(args) == 1 {
				q.Set("page", args[0])
			}
			path := withQuery(r.base()+"/uptime", q)
			// draw fetches the views and writes them to out
			draw := func(out io.Writer) error {
				var views pageOf[uptimeView]
				raw, err := c.DoRaw(cmd.Context(), "GET", path, nil, &views)
				if err != nil {
					return err
				}
				if f.asJSON {
					(&cli.Printer{Out: out}).JSON(raw)
					return nil
				}
				if f.quiet {
					return nil
				}
				if len(views.Items) == 0 {
					fmt.Fprintln(out, "no projects")
					return nil
				}
				cols := width
				if cols <= 0 {
					cols = terminalWidth(cmd.OutOrStdout())
				}
				for i, v := range views.Items {
					if i > 0 {
						fmt.Fprintln(out)
					}
					printUptime(out, p, v, cols, past)
				}
				return nil
			}
			if !watch {
				return draw(cmd.OutOrStdout())
			}
			return watchUptime(cmd.Context(), cmd.OutOrStdout(), interval, draw)
		},
	}
	f.add(cmd, true)
	w.add(cmd)
	cmd.Flags().IntVar(&days, "days", 90, "the window: 7, 30 or 90 days")
	cmd.Flags().StringArrayVar(&tags, "tag", nil, "only monitors with this tag; repeat for any of several")
	cmd.Flags().IntVar(&width, "width", 0, "columns to draw in (default: the terminal's, or 80)")
	cmd.Flags().IntVar(&past, "past-incidents", 10, "how many past incidents to list; 0 leaves them out")
	// 0.4.0 called it --past; the old name still works
	cmd.Flags().IntVar(&past, "past", 10, "")
	_ = cmd.Flags().MarkHidden("past")
	cmd.Flags().BoolVar(&watch, "watch", false, "keep the view on screen and refresh it until interrupted")
	cmd.Flags().DurationVar(&interval, "interval", 30*time.Second, "how often --watch refreshes")
	return cmd
}

// watchUptime draws the view now and again every interval until ctx
// ends. On a terminal it takes the alternate screen and redraws in
// place, so the scrollback is as it was afterwards; elsewhere it writes
// one view after another. The first failure is the command's; a later
// one is noted under the last view and the next refresh tries again.
func watchUptime(ctx context.Context, out io.Writer, interval time.Duration, draw func(io.Writer) error) error {
	tty := false
	if f, ok := out.(*os.File); ok {
		tty = term.IsTerminal(int(f.Fd()))
	}
	var frame bytes.Buffer
	if err := draw(&frame); err != nil {
		return err
	}
	if tty {
		fmt.Fprint(out, "\x1b[?1049h\x1b[?25l") // alternate screen, cursor hidden
		defer fmt.Fprint(out, "\x1b[?25h\x1b[?1049l")
	}
	show := func(note string) {
		text := frame.String()
		if note != "" {
			text += "\n" + note + "\n"
		}
		if !tty {
			fmt.Fprint(out, text+"\n")
			return
		}
		// home, each line cleared to its end, then the rest of the screen
		fmt.Fprint(out, "\x1b[H"+strings.ReplaceAll(text, "\n", "\x1b[K\n")+"\x1b[J")
	}
	show("")
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		var next bytes.Buffer
		err := draw(&next)
		switch {
		case ctx.Err() != nil:
			return nil
		case err != nil:
			show(fmt.Sprintf("could not refresh at %s: %v", time.Now().Format("15:04:05"), err))
		default:
			frame = next
			show("")
		}
	}
}

// terminalWidth is the width to draw in: the terminal's when out is one,
// else $COLUMNS, else 80.
func terminalWidth(out io.Writer) int {
	if f, ok := out.(*os.File); ok {
		if w, _, err := term.GetSize(int(f.Fd())); err == nil && w > 0 {
			return w
		}
	}
	if w, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && w > 0 {
		return w
	}
	return 80
}

const (
	uptimeNameMax = 28 // longer names are cut
	uptimeBarMin  = 10 // the bar never folds below this many cells
)

var banners = map[string]string{"up": "up", "late": "late", "down": "down", "maintenance": "paused"}

// printUptime draws one view: the banner, a bar per monitor by group,
// then the incidents.
func printUptime(out io.Writer, p *cli.Printer, v uptimeView, width, past int) {
	loc, err := time.LoadLocation(v.Timezone)
	if err != nil {
		loc = time.UTC
	}
	banner := "All systems operational"
	switch v.State {
	case "down":
		banner = plural(v.Down, "service", "services") + " down"
	case "late":
		banner = plural(v.Late, "service", "services") + " late"
	case "maintenance":
		banner = "Maintenance"
	}
	// the banner takes its state's glyph and colour, with its own words
	glyph := p.Glyph(banners[v.State])
	fmt.Fprintf(out, "%s  ·  %s %s\n", v.Title, glyph, banner)

	nameW, stateW, pctW, monitors := 0, 0, 0, 0
	for _, g := range v.Groups {
		for _, m := range g.Monitors {
			monitors++
			nameW = max(nameW, len([]rune(m.Name)))
			stateW = max(stateW, len([]rune(m.State))+2)
			pctW = max(pctW, len(m.Uptime))
		}
	}
	nameW = min(nameW, uptimeNameMax)
	// "  name  state  bar  pct"
	room := max(width-2-nameW-2-stateW-2-2-pctW, uptimeBarMin)
	per := 1
	for _, g := range v.Groups {
		fmt.Fprintf(out, "\n%s\n", g.Name)
		for _, m := range g.Monitors {
			cells, n := cli.UptimeCells(m.Days, room)
			per = n
			state := p.State(m.State) + strings.Repeat(" ", stateW-len([]rune(m.State))-2)
			fmt.Fprintf(out, "  %s  %s  %s  %s\n", cli.Pad(m.Name, nameW), state, p.UptimeBar(cells), m.Uptime)
		}
	}
	if monitors == 0 {
		fmt.Fprintln(out, "\nno monitors")
	} else {
		fold := ""
		if per > 1 {
			fold = fmt.Sprintf(", %d days a cell", per)
		}
		fmt.Fprintf(out, "\n%d days to today%s  ·  %s\n", v.Days, fold, p.BarLegend())
	}

	// an incident's row: the monitor's name and, where the view covers
	// several projects, the project
	type row struct{ name, project, when, tail string }
	table := func(title string, rows []row, more int) {
		fmt.Fprintf(out, "\n%s\n", title)
		nameW, projectW := 0, 0
		for _, r := range rows {
			nameW, projectW = max(nameW, len([]rune(r.name))), max(projectW, len([]rune(r.project)))
		}
		nameW = min(nameW, uptimeNameMax)
		for _, r := range rows {
			line := "  " + cli.Pad(r.name, nameW)
			if v.Project == "" {
				line += "  " + cli.Pad(r.project, projectW)
			}
			fmt.Fprintln(out, line+"  "+r.when+r.tail)
		}
		if more > 0 {
			fmt.Fprintf(out, "  and %d earlier\n", more)
		}
	}
	rowOf := func(i uptimeIncident) row {
		r := row{name: i.MonitorName, project: i.Project}
		if r.name == "" {
			r.name = i.Monitor
		}
		if i.Note != "" {
			r.tail = "  " + i.Note
		}
		return r
	}
	if len(v.OpenIncidents) > 0 {
		rows := make([]row, 0, len(v.OpenIncidents))
		for _, i := range v.OpenIncidents {
			r := rowOf(i)
			r.when = "since " + i.OpenedAt.In(loc).Format("2 Jan 15:04") + " · " + timefmt.Span(v.GeneratedAt.Sub(i.OpenedAt))
			if i.AckedBy != "" {
				r.tail = "  acked by " + i.AckedBy + r.tail
			}
			rows = append(rows, r)
		}
		table("Open incidents", rows, 0)
	}
	if len(v.PastIncidents) > 0 && past > 0 {
		shown := v.PastIncidents[:min(past, len(v.PastIncidents))]
		rows := make([]row, 0, len(shown))
		for _, i := range shown {
			r := rowOf(i)
			r.when = i.OpenedAt.In(loc).Format("2 Jan 15:04")
			if i.ResolvedAt != nil {
				r.when += " · " + timefmt.Span(i.ResolvedAt.Sub(i.OpenedAt))
			}
			rows = append(rows, r)
		}
		table("Past incidents", rows, len(v.PastIncidents)-len(shown)+v.PastMore)
	}
	fmt.Fprintf(out, "\nupdated %s %s\n", timefmt.Clock(v.GeneratedAt, loc), v.GeneratedAt.In(loc).Format("MST"))
}

// pageRef is a status page in a list, from …/pages or /status-pages.
type pageRef struct {
	Org         string `json:"org"`
	Project     string `json:"project"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Public      bool   `json:"public"`
	HasPassword bool   `json:"has_password"`
	URL         string `json:"url"`
}

// listPages lists the status pages the key reads.
func listPages(ctx context.Context, c *cli.Client, r reach, q map[string][]string) ([]pageRef, []byte, error) {
	if !r.wide() {
		items, raw, err := listAll[pageRef](ctx, c, "/status-pages")
		for i := range items {
			items[i].Org, items[i].Project = r.Org, r.Project
		}
		return items, raw, err
	}
	return listAll[pageRef](ctx, c, withQuery(r.base()+"/pages", q))
}

func newPagesCmd(g *globals) *cobra.Command {
	f := &clientFlags{g: g}
	w := &wideFlags{}
	cmd := &cobra.Command{
		Use:   "pages",
		Short: "List the status pages the key reads",
		Long:  "Lists status pages with their slugs, for vink uptime <slug>. An org key lists the org's own pages and its projects' pages, an instance admin key those of every org. Pages are made and changed with vink apply or in the web UI.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, _, _, p, err := f.connect(cmd)
			if err != nil {
				return err
			}
			if w.project != "" {
				return cli.UserError("vink pages takes --org only")
			}
			r, q, err := w.resolve(cmd, c)
			if err != nil {
				return err
			}
			items, raw, err := listPages(cmd.Context(), c, r, q)
			if err != nil {
				return err
			}
			if f.asJSON {
				p.JSON(raw)
				return nil
			}
			if len(items) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no status pages")
				return nil
			}
			rows := make([][]string, 0, len(items))
			for _, it := range items {
				of := "org"
				if it.Project != "" {
					of = "project " + it.Project
				}
				if r.Kind == reachAdmin {
					of = it.Org
					if it.Project != "" {
						of += "/" + it.Project
					}
				}
				access := "public"
				if !it.Public {
					access = "password"
				}
				rows = append(rows, []string{it.Slug, it.Title, of, access, it.URL})
			}
			p.Table([]string{"SLUG", "TITLE", "OF", "ACCESS", "URL"}, rows)
			return nil
		},
	}
	f.add(cmd, true)
	cmd.Flags().StringVar(&w.org, "org", "", "only this org, with an admin key")
	return cmd
}

// pageSlugs completes vink uptime's argument.
func pageSlugs(ctx context.Context, c *cli.Client) ([]string, error) {
	var me struct {
		Key *struct {
			Kind string `json:"kind"`
		} `json:"key"`
		Org *struct {
			Slug string `json:"slug"`
		} `json:"org"`
	}
	if err := c.Do(ctx, "GET", "/me", nil, &me); err != nil {
		return nil, err
	}
	r := reach{Kind: reachProject}
	if me.Key != nil && me.Key.Kind != "" {
		r.Kind = me.Key.Kind
	}
	if me.Org != nil {
		r.Org = me.Org.Slug
	}
	items, _, err := listPages(ctx, c, r, nil)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Slug+"\t"+it.Title)
	}
	return out, nil
}
