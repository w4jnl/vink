package main

import (
	"context"
	"fmt"
	"net/url"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/w4jnl/vink/internal/cli"
)

// How far a key reads: a project key its project, an org key every
// project of its org, an instance admin key every org.
const (
	reachProject = "project"
	reachOrg     = "org"
	reachAdmin   = "admin"
)

// wideFlags narrow a read across projects.
type wideFlags struct {
	org     string
	project string
}

func (w *wideFlags) add(cmd *cobra.Command) {
	cmd.Flags().StringVar(&w.project, "project", "", "only this project, with an org key or an admin key")
	cmd.Flags().StringVar(&w.org, "org", "", "only this org, with an admin key")
}

// reach is what the context's key reads, as /me says.
type reach struct {
	Kind    string
	Org     string
	Project string
	Name    string // the project's name, for a project key
}

// base is the API path the key's reads across projects live under.
func (r reach) base() string {
	switch r.Kind {
	case reachOrg:
		return "/orgs/" + url.PathEscape(r.Org)
	case reachAdmin:
		return "/admin"
	}
	return ""
}

// wide reports whether the key reads more than one project.
func (r reach) wide() bool { return r.Kind != reachProject }

// askReach asks the server what the key reads.
func askReach(ctx context.Context, c *cli.Client) (reach, error) {
	var me struct {
		Key *struct {
			Kind string `json:"kind"`
		} `json:"key"`
		Org *struct {
			Slug string `json:"slug"`
		} `json:"org"`
		Project *struct {
			Slug string `json:"slug"`
			Name string `json:"name"`
		} `json:"project"`
	}
	if err := c.Do(ctx, "GET", "/me", nil, &me); err != nil {
		return reach{}, err
	}
	r := reach{Kind: reachProject}
	if me.Key != nil && me.Key.Kind != "" {
		r.Kind = me.Key.Kind
	}
	if me.Org != nil {
		r.Org = me.Org.Slug
	}
	if me.Project != nil {
		r.Project, r.Name = me.Project.Slug, me.Project.Name
	}
	return r, nil
}

// resolve asks the server what the key is and checks the flags against
// it. The query carries the flags a wide read takes.
func (w *wideFlags) resolve(cmd *cobra.Command, c *cli.Client) (reach, url.Values, error) {
	r, err := askReach(cmd.Context(), c)
	if err != nil {
		return reach{}, nil, err
	}
	q := url.Values{}
	switch r.Kind {
	case reachProject:
		if w.org != "" || w.project != "" {
			return r, nil, cli.UserError("this context's key reads the project %s/%s only; --org and --project take an org key or an admin key", r.Org, r.Project)
		}
	case reachOrg:
		if w.org != "" && w.org != r.Org {
			return r, nil, cli.UserError("this context's key reads the org %s only; --org takes an admin key", r.Org)
		}
		if w.project != "" {
			q.Set("project", w.project)
		}
	case reachAdmin:
		if w.org != "" {
			q.Set("org", w.org)
		}
		if w.project != "" {
			q.Set("project", w.project)
		}
	default:
		return r, nil, cli.UserError("the server names a key kind this vink does not know: %s", r.Kind)
	}
	return r, q, nil
}

// withQuery appends q to path.
func withQuery(path string, q url.Values) string {
	if len(q) == 0 {
		return path
	}
	return path + "?" + q.Encode()
}

// projectOverview is one project in a read across projects.
type projectOverview struct {
	Org           string         `json:"org"`
	Project       string         `json:"project"`
	Name          string         `json:"name"`
	Counts        map[string]int `json:"counts"`
	Total         int            `json:"total"`
	OpenIncidents int            `json:"open_incidents"`
}

// where names a project for a reader of the key's reach: the project
// alone under an org key, org/project under an admin key.
func (r reach) where(org, project string) string {
	if r.Kind == reachAdmin {
		return org + "/" + project
	}
	return project
}

func newProjectsCmd(g *globals) *cobra.Command {
	f := &clientFlags{g: g}
	w := &wideFlags{}
	cmd := &cobra.Command{
		Use:   "projects",
		Short: "List the projects the key reads, with their monitors by state",
		Long:  "Lists each project with its monitors by state and its open incidents. An org key lists every project of its org, an instance admin key every project of every org, and a project key its own project.",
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
			var (
				items []projectOverview
				raw   []byte
			)
			if r.wide() {
				if items, raw, err = listAll[projectOverview](cmd.Context(), c, withQuery(r.base()+"/projects", q)); err != nil {
					return err
				}
			} else {
				var st statusPayload
				if raw, err = c.DoRaw(cmd.Context(), "GET", "/status", nil, &st); err != nil {
					return err
				}
				items = []projectOverview{{Org: r.Org, Project: r.Project, Name: r.Name, Counts: st.Counts, Total: st.Total, OpenIncidents: len(st.OpenIncidents)}}
			}
			if f.asJSON {
				p.JSON(raw)
				return nil
			}
			if f.quiet {
				return nil
			}
			if len(items) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no projects")
				return nil
			}
			header := []string{"PROJECT", "NAME", "MONITORS", "UP", "LATE", "DOWN", "PAUSED", "NEW", "INCIDENTS"}
			if r.Kind == reachAdmin {
				header = append([]string{"ORG"}, header...)
			}
			rows := make([][]string, 0, len(items))
			for _, it := range items {
				row := []string{it.Project, it.Name, count(it.Total)}
				for _, s := range []string{"up", "late", "down", "paused", "new"} {
					row = append(row, count(it.Counts[s]))
				}
				row = append(row, count(it.OpenIncidents))
				if r.Kind == reachAdmin {
					row = append([]string{it.Org}, row...)
				}
				rows = append(rows, row)
			}
			p.Table(header, rows)
			return nil
		},
	}
	f.add(cmd, true)
	w.add(cmd)
	return cmd
}

// count prints a number, a dash for none.
func count(n int) string {
	if n == 0 {
		return "-"
	}
	return strconv.Itoa(n)
}

// plural is "1 project" or "3 projects".
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
