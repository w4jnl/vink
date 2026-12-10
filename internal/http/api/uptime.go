package api

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/http/web/view"
	"github.com/w4jnl/vink/internal/service"
)

// Uptime is a status page as data: each monitor's state per day, its
// share of time up, and the incidents. Without ?page= it covers what the
// caller reads, as a page over it would; with ?page= it is that status
// page, with the page's own projects, tags, grouping and incidents.

// UptimeOut is one status view.
type UptimeOut struct {
	Org string `json:"org"`
	// Project is set when the view covers one project.
	Project string `json:"project,omitempty"`
	// Page is the status page's slug, absent on a view no page defines.
	Page  string `json:"page,omitempty"`
	Title string `json:"title"`
	// State is the banner: down, maintenance, late or up.
	State       string `json:"state"`
	Down        int    `json:"down"`
	Late        int    `json:"late"`
	Maintenance bool   `json:"maintenance"`
	// Days is how many days each monitor's days cover, oldest first.
	Days     int              `json:"days"`
	Timezone string           `json:"timezone"`
	Groups   []UptimeGroupOut `json:"groups"`
	// OpenIncidents is empty on a page set to list none.
	OpenIncidents []WideIncidentOut `json:"open_incidents"`
	// PastIncidents were resolved within the window, newest first;
	// PastMore counts the ones left out.
	PastIncidents []WideIncidentOut `json:"past_incidents"`
	PastMore      int               `json:"past_more"`
	GeneratedAt   time.Time         `json:"generated_at"`
}

// UptimeGroupOut is one tag's or one project's monitors.
type UptimeGroupOut struct {
	Name     string             `json:"name"`
	Monitors []UptimeMonitorOut `json:"monitors"`
}

// UptimeMonitorOut is one monitor's row.
type UptimeMonitorOut struct {
	Project    string       `json:"project"`
	Slug       string       `json:"slug"`
	Name       string       `json:"name"`
	State      domain.State `json:"state"`
	StateSince time.Time    `json:"state_since"`
	// Uptime is the share of the window spent up, as "99.96%", or "no data".
	Uptime string `json:"uptime"`
	// Days are up, late, down or none, one per day, oldest first.
	Days []string `json:"days"`
}

// uptimeDays reads ?days=: 7, 30 or 90, the default.
func uptimeDays(r *http.Request) (int, error) {
	switch v := r.URL.Query().Get("days"); v {
	case "", "90":
		return 90, nil
	case "30":
		return 30, nil
	case "7":
		return 7, nil
	default:
		return 0, badRequest("days must be 7, 30 or 90, not %q", v)
	}
}

// uptimeOut turns a gathered page into its view.
func (a *API) uptimeOut(r *http.Request, org *domain.Org, page *domain.StatusPage, days int) (UptimeOut, error) {
	now := a.svc.Now()
	st, err := a.svc.PublicStatus(r.Context(), page, now)
	if err != nil {
		return UptimeOut{}, err
	}
	out := UptimeOut{Org: org.Slug, Title: page.Title, State: "up", Down: st.Down, Late: st.Late, Maintenance: st.Maintenance, Days: days,
		Timezone: st.Location.String(), Groups: make([]UptimeGroupOut, 0, len(st.Groups)), OpenIncidents: []WideIncidentOut{}, PastIncidents: []WideIncidentOut{},
		PastMore: st.PastMore, GeneratedAt: now}
	if page.ID != "" {
		out.Page = page.Slug
	}
	switch {
	case st.Down > 0:
		out.State = "down"
	case st.Maintenance:
		out.State = "maintenance"
	case st.Late > 0:
		out.State = "late"
	}
	slugOf := func(projectID string) string {
		if pr := st.ProjectOf(projectID); pr != nil {
			return pr.Slug
		}
		return ""
	}
	if !page.IsOrg() {
		out.Project = slugOf(page.ProjectID)
	}
	window := time.Duration(days) * 24 * time.Hour
	for _, g := range st.Groups {
		group := UptimeGroupOut{Name: g.Name, Monitors: make([]UptimeMonitorOut, 0, len(g.Monitors))}
		for _, m := range g.Monitors {
			cells := view.DayBar(now, m.CreatedAt, m.State, st.Events[m.ID]).Cells
			group.Monitors = append(group.Monitors, UptimeMonitorOut{Project: slugOf(m.ProjectID), Slug: m.Slug, Name: m.Name, State: m.State, StateSince: m.StateSince,
				Uptime: view.UpPercent(now, m.CreatedAt, m.State, st.Events[m.ID], window), Days: cells[len(cells)-days:]})
		}
		out.Groups = append(out.Groups, group)
	}
	wide := func(i *domain.Incident) WideIncidentOut {
		return WideIncidentOut{Org: org.Slug, Project: slugOf(i.ProjectID), IncidentOut: incidentOut(i)}
	}
	if open, _ := page.IncidentWindow(); open {
		for _, i := range st.Incidents {
			out.OpenIncidents = append(out.OpenIncidents, wide(i))
		}
	}
	for _, i := range st.PastIncidents {
		out.PastIncidents = append(out.PastIncidents, wide(i))
	}
	return out, nil
}

// pageFunc finds the status page ?page= names, within the caller's reach.
type pageFunc func(r *http.Request, slug string) (*domain.StatusPage, error)

// orgPage finds a page of the caller's org: the org's own or one of a
// project of it.
func (a *API) orgPage(r *http.Request, slug string) (*domain.StatusPage, error) {
	p, err := a.svc.StatusPageBySlug(r.Context(), slug)
	if err != nil || p.OrgID != scope(r).OrgID {
		return nil, domain.NotFound("status page")
	}
	return p, nil
}

// adminPage finds any page of the instance.
func (a *API) adminPage(r *http.Request, slug string) (*domain.StatusPage, error) {
	return a.svc.StatusPageBySlug(r.Context(), slug)
}

// namedPage answers ?page=: that one page as the only view.
func (a *API) namedPage(w http.ResponseWriter, r *http.Request, p *domain.StatusPage, days int) error {
	q := r.URL.Query()
	if q.Get("tag") != "" || q.Get("project") != "" || q.Get("org") != "" {
		return badRequest("page shows what the status page is set to show; leave out tag, project and org")
	}
	org, err := a.svc.OrgByID(r.Context(), p.OrgID)
	if err != nil {
		return err
	}
	out, err := a.uptimeOut(r, org, p, days)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, page[UptimeOut]{Items: []UptimeOut{out}})
	return nil
}

// incidentsFor is the incidents setting of a view no page defines: the
// open ones and those resolved within its days.
func incidentsFor(days int) string { return strconv.Itoa(days) + "d" }

// projectUptime is the caller's project as a status view, grouped by tag.
func (a *API) projectUptime(w http.ResponseWriter, r *http.Request) error {
	sc := scope(r)
	days, err := uptimeDays(r)
	if err != nil {
		return err
	}
	if slug := r.URL.Query().Get("page"); slug != "" {
		p, err := a.svc.StatusPage(r.Context(), sc, slug)
		if err != nil {
			return err
		}
		return a.namedPage(w, r, p, days)
	}
	project, err := a.svc.Project(r.Context(), sc)
	if err != nil {
		return err
	}
	org, err := a.svc.OrgByID(r.Context(), project.OrgID)
	if err != nil {
		return err
	}
	pg := &domain.StatusPage{OrgID: org.ID, ProjectID: project.ID, Title: project.Name, GroupBy: domain.GroupByTag, Incidents: incidentsFor(days), MatchTags: tagFilter(r)}
	out, err := a.uptimeOut(r, org, pg, days)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, page[UptimeOut]{Items: []UptimeOut{out}})
	return nil
}

func tagFilter(r *http.Request) []string {
	return domain.NormalizeTags(r.URL.Query()["tag"])
}

// wideUptime is one status view per org in reach, grouped by project.
func (a *API) wideUptime(targets targetsFunc, pageBy pageFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		days, err := uptimeDays(r)
		if err != nil {
			return err
		}
		if slug := r.URL.Query().Get("page"); slug != "" {
			p, err := pageBy(r, slug)
			if err != nil {
				return err
			}
			return a.namedPage(w, r, p, days)
		}
		ts, err := targets(r)
		if err != nil {
			return err
		}
		items := []UptimeOut{}
		for i := 0; i < len(ts); {
			org := ts[i].org
			pg := &domain.StatusPage{OrgID: org.ID, Title: org.Name, GroupBy: domain.GroupByProject, Incidents: incidentsFor(days), MatchTags: tagFilter(r)}
			for ; i < len(ts) && ts[i].org.ID == org.ID; i++ {
				pg.Projects = append(pg.Projects, ts[i].project.ID)
			}
			out, err := a.uptimeOut(r, org, pg, days)
			if err != nil {
				return err
			}
			items = append(items, out)
		}
		writeJSON(w, http.StatusOK, page[UptimeOut]{Items: items})
		return nil
	}
}

// PageRefOut names a status page in a list across projects.
type PageRefOut struct {
	Org string `json:"org"`
	// Project is empty for a page of the org itself.
	Project     string `json:"project,omitempty"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Public      bool   `json:"public"`
	HasPassword bool   `json:"has_password"`
	URL         string `json:"url"`
}

func pageRef(svc *service.Service, org *domain.Org, project string, p *domain.StatusPage) PageRefOut {
	full := statusPageOut(svc, p)
	return PageRefOut{Org: org.Slug, Project: project, Slug: p.Slug, Title: p.Title, Public: p.Public, HasPassword: full.HasPassword, URL: full.URL}
}

// orgsFunc lists the orgs a request reaches, by slug.
type orgsFunc func(r *http.Request) ([]*domain.Org, error)

func (a *API) ownOrg(r *http.Request) ([]*domain.Org, error) {
	org, err := a.svc.OrgByID(r.Context(), scope(r).OrgID)
	if err != nil {
		return nil, domain.NotFound("org")
	}
	return []*domain.Org{org}, nil
}

func (a *API) everyOrg(r *http.Request) ([]*domain.Org, error) {
	orgs, err := a.svc.ListOrgs(r.Context(), scope(r))
	if err != nil {
		return nil, err
	}
	sort.SliceStable(orgs, func(i, j int) bool { return orgs[i].Slug < orgs[j].Slug })
	want := r.URL.Query().Get("org")
	if want == "" {
		return orgs, nil
	}
	for _, o := range orgs {
		if o.Slug == want {
			return []*domain.Org{o}, nil
		}
	}
	return nil, domain.NotFound("org")
}

// widePages lists every status page in reach: each org's own pages, then
// its projects' pages, by title.
func (a *API) widePages(orgs orgsFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		list, err := orgs(r)
		if err != nil {
			return err
		}
		ctx := r.Context()
		items := []PageRefOut{}
		for _, org := range list {
			reader := domain.Scope{OrgID: org.ID, Role: domain.RoleViewer, Actor: scope(r).Actor}
			own, err := a.svc.OrgStatusPagesInReach(ctx, reader)
			if err != nil {
				return err
			}
			for _, p := range own {
				items = append(items, pageRef(a.svc, org, "", p))
			}
			projects, err := a.svc.ListProjects(ctx, reader)
			if err != nil {
				return err
			}
			sort.SliceStable(projects, func(i, j int) bool { return projects[i].Slug < projects[j].Slug })
			for _, pr := range projects {
				psc := reader
				psc.ProjectID = pr.ID
				pages, err := a.svc.ListStatusPages(ctx, psc)
				if err != nil {
					return fmt.Errorf("pages of %s/%s: %w", org.Slug, pr.Slug, err)
				}
				for _, p := range pages {
					items = append(items, pageRef(a.svc, org, pr.Slug, p))
				}
			}
		}
		writeJSON(w, http.StatusOK, page[PageRefOut]{Items: items})
		return nil
	}
}
