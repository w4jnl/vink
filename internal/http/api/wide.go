package api

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/service"
)

// Reads across projects. An org key, or a session with a role in the
// org, reads every project of the org under /orgs/{org}; an instance
// admin reads every org under /admin. Each handler walks the projects in
// reach and reads each one through the project-scoped service calls, so
// tenancy stays where it is everywhere else.

// mountWide registers the org-level reads; mountAdmin adds the same
// handlers under /admin.
func (a *API) mountWide(mux *http.ServeMux) {
	a.registerOrgRead(mux, "/projects", a.wideProjects(a.orgTargets))
	a.registerOrgRead(mux, "/monitors", a.wideMonitors(a.orgTargets))
	a.registerOrgRead(mux, "/status", a.wideStatus(a.orgTargets))
	a.registerOrgRead(mux, "/uptime", a.wideUptime(a.orgTargets, a.orgPage))
	a.registerOrgRead(mux, "/pages", a.widePages(a.ownOrg))
}

// target is one project a wide read covers, and the scope to read it by.
type target struct {
	org     *domain.Org
	project *domain.Project
	sc      domain.Scope
}

// targetsFunc lists the projects a request reaches, by org then name.
type targetsFunc func(r *http.Request) ([]target, error)

// orgTargets are the projects of the caller's org, or the one ?project=
// names.
func (a *API) orgTargets(r *http.Request) ([]target, error) {
	sc := scope(r)
	org, err := a.svc.OrgByID(r.Context(), sc.OrgID)
	if err != nil {
		return nil, domain.NotFound("org")
	}
	return a.projectTargets(r, org, func(p *domain.Project) domain.Scope {
		psc := sc
		psc.ProjectID = p.ID
		return psc
	})
}

// adminTargets are every org's projects, or those ?org= and ?project=
// name. An instance admin reads them as a viewer.
func (a *API) adminTargets(r *http.Request) ([]target, error) {
	sc := scope(r)
	orgs, err := a.svc.ListOrgs(r.Context(), sc)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(orgs, func(i, j int) bool { return orgs[i].Slug < orgs[j].Slug })
	want := r.URL.Query().Get("org")
	var out []target
	found := want == ""
	for _, org := range orgs {
		if want != "" && org.Slug != want {
			continue
		}
		found = true
		ts, err := a.projectTargets(r, org, func(p *domain.Project) domain.Scope {
			return domain.Scope{OrgID: org.ID, ProjectID: p.ID, Role: domain.RoleViewer, Actor: sc.Actor}
		})
		if err != nil {
			if want == "" && r.URL.Query().Get("project") != "" {
				continue // the named project lives in another org
			}
			return nil, err
		}
		out = append(out, ts...)
	}
	if !found {
		return nil, domain.NotFound("org")
	}
	if len(out) == 0 && r.URL.Query().Get("project") != "" {
		return nil, domain.NotFound("project")
	}
	return out, nil
}

func (a *API) projectTargets(r *http.Request, org *domain.Org, scopeOf func(*domain.Project) domain.Scope) ([]target, error) {
	projects, err := a.svc.ListProjects(r.Context(), domain.Scope{OrgID: org.ID})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(projects, func(i, j int) bool { return strings.ToLower(projects[i].Name) < strings.ToLower(projects[j].Name) })
	want := r.URL.Query().Get("project")
	out := make([]target, 0, len(projects))
	for _, p := range projects {
		if want != "" && p.Slug != want {
			continue
		}
		out = append(out, target{org: org, project: p, sc: scopeOf(p)})
	}
	if want != "" && len(out) == 0 {
		return nil, domain.NotFound("project")
	}
	return out, nil
}

// ProjectOverviewOut is one project in a read across projects: its
// monitors by state and how many incidents are open.
type ProjectOverviewOut struct {
	Org           string               `json:"org"`
	Project       string               `json:"project"`
	Name          string               `json:"name"`
	Timezone      string               `json:"timezone"`
	Counts        map[domain.State]int `json:"counts"`
	Total         int                  `json:"total"`
	OpenIncidents int                  `json:"open_incidents"`
}

// WideMonitorOut is a monitor with the org and project it lives in.
type WideMonitorOut struct {
	Org     string `json:"org"`
	Project string `json:"project"`
	MonitorOut
}

// WideIncidentOut is an incident with the org and project it lives in.
type WideIncidentOut struct {
	Org     string `json:"org"`
	Project string `json:"project"`
	IncidentOut
}

// WideStatusOut is the summary across projects: the totals, the open
// incidents and each project's own counts.
type WideStatusOut struct {
	Counts        map[domain.State]int `json:"counts"`
	Total         int                  `json:"total"`
	OpenIncidents []WideIncidentOut    `json:"open_incidents"`
	OldestLate    *time.Time           `json:"oldest_late_since"`
	Projects      []ProjectOverviewOut `json:"projects"`
	GeneratedAt   time.Time            `json:"generated_at"`
}

func overviewOut(t target, s *service.StatusSummary) ProjectOverviewOut {
	return ProjectOverviewOut{Org: t.org.Slug, Project: t.project.Slug, Name: t.project.Name, Timezone: t.project.Timezone,
		Counts: s.Counts, Total: s.Total, OpenIncidents: len(s.OpenIncidents)}
}

func (a *API) wideProjects(targets targetsFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		ts, err := targets(r)
		if err != nil {
			return err
		}
		items := make([]ProjectOverviewOut, 0, len(ts))
		for _, t := range ts {
			s, err := a.svc.Status(r.Context(), t.sc)
			if err != nil {
				return err
			}
			items = append(items, overviewOut(t, s))
		}
		writeJSON(w, http.StatusOK, page[ProjectOverviewOut]{Items: items})
		return nil
	}
}

// wideMonitors lists the monitors of every project in reach, by org,
// project and name, in one page.
func (a *API) wideMonitors(targets targetsFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		f := service.MonitorFilter{Tag: q.Get("tag"), Query: q.Get("q"), State: domain.State(q.Get("state")), Kind: domain.Kind(q.Get("kind"))}
		if f.State != "" && !f.State.Valid() {
			return badRequest("unknown state %q", f.State)
		}
		if f.Kind != "" && !f.Kind.Valid() {
			return badRequest("unknown kind %q", f.Kind)
		}
		ts, err := targets(r)
		if err != nil {
			return err
		}
		items := []WideMonitorOut{}
		for _, t := range ts {
			monitors, err := a.svc.ListMonitors(r.Context(), t.sc, f)
			if err != nil {
				return err
			}
			for _, m := range monitors {
				items = append(items, WideMonitorOut{Org: t.org.Slug, Project: t.project.Slug, MonitorOut: monitorOut(a.svc, t.project, m, t.sc.CanSeePingKey())})
			}
		}
		writeJSON(w, http.StatusOK, page[WideMonitorOut]{Items: items})
		return nil
	}
}

func (a *API) wideStatus(targets targetsFunc) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		ts, err := targets(r)
		if err != nil {
			return err
		}
		out := WideStatusOut{Counts: map[domain.State]int{}, OpenIncidents: []WideIncidentOut{}, Projects: make([]ProjectOverviewOut, 0, len(ts)), GeneratedAt: a.svc.Now()}
		for _, st := range domain.States {
			out.Counts[st] = 0
		}
		for _, t := range ts {
			s, err := a.svc.Status(r.Context(), t.sc)
			if err != nil {
				return err
			}
			out.Projects = append(out.Projects, overviewOut(t, s))
			out.Total += s.Total
			for st, n := range s.Counts {
				out.Counts[st] += n
			}
			for _, i := range s.OpenIncidents {
				out.OpenIncidents = append(out.OpenIncidents, WideIncidentOut{Org: t.org.Slug, Project: t.project.Slug, IncidentOut: incidentOut(i)})
			}
			if s.OldestLate != nil && (out.OldestLate == nil || s.OldestLate.Before(*out.OldestLate)) {
				out.OldestLate = s.OldestLate
			}
		}
		sort.SliceStable(out.OpenIncidents, func(i, j int) bool { return out.OpenIncidents[i].OpenedAt.After(out.OpenIncidents[j].OpenedAt) })
		writeJSON(w, http.StatusOK, out)
		return nil
	}
}
