package web

import (
	"net/http"

	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/http/web/ui"
)

// The channels and routes tabs of the org settings: /o/{org}/admin/channels
// and /o/{org}/admin/routes, the add panel on ?add=1, the edit panel on
// ?edit={id}. They share the project tabs' panels; an org route also picks
// the projects it covers, none meaning every project.

type orgAlertsData struct {
	adminData
	Panel    *panelData
	Channels []channelRow
	Lost     *lostAlerts
	Routes   []routeRow
}

// orgAlertsTab renders the channels or the routes tab; htmx gets the tab
// alone.
func (h *Web) orgAlertsTab(c *reqCtx, status int, tab string, o settingsOpts) error {
	ad, err := h.adminData(c, tab)
	if err != nil {
		return err
	}
	ctx := c.r.Context()
	routes, err := h.svc.ListOrgRoutes(ctx, c.scope)
	if err != nil {
		return err
	}
	d := orgAlertsData{adminData: ad, Panel: o.panel}
	switch tab {
	case "channels":
		channels, err := h.svc.ListOrgChannels(ctx, c.scope)
		if err != nil {
			return err
		}
		if d.Channels, d.Lost, err = h.channelsView(c, ad.TabPath, channels, routes, o.notes, h.orgLocation(c)); err != nil {
			return err
		}
	case "routes":
		projects, err := h.svc.ListProjects(ctx, c.scope)
		if err != nil {
			return err
		}
		names := make(map[string]string, len(projects))
		for _, pr := range projects {
			names[pr.ID] = pr.Name
		}
		d.Routes = routeRows(ad.TabPath, routes, names)
	}
	name := "layout"
	if c.htmx() {
		name = "admin-" + tab
	}
	return h.render(c, status, "admin", name, d)
}

// --- routes ---------------------------------------------------------------

// orgRoutePanel is the route panel with the org's channels and a box for
// each of its projects.
func (h *Web) orgRoutePanel(c *reqCtx, rt *domain.Route, projects []*domain.Project) (*panelData, error) {
	channels, err := h.svc.ListOrgChannels(c.r.Context(), c.scope)
	if err != nil {
		return nil, err
	}
	p := routePanelAt(c, c.orgPath()+"/routes", channels, rt)
	p.Org = true
	chosen := map[string]bool{}
	if rt != nil {
		for _, id := range rt.Projects {
			chosen[id] = true
		}
	}
	for _, pr := range projects {
		p.ProjectChecks = append(p.ProjectChecks, ui.CheckboxProps{Label: pr.Name, Name: "projects", Value: pr.ID, Checked: chosen[pr.ID], Attrs: ui.Attr("form", "route-form")})
	}
	return p, nil
}

func (h *Web) orgRoutesList(c *reqCtx) error {
	ctx := c.r.Context()
	q := c.r.URL.Query()
	var o settingsOpts
	if q.Has("add") || q.Get("edit") != "" {
		projects, err := h.svc.ListProjects(ctx, c.scope)
		if err != nil {
			return err
		}
		var rt *domain.Route
		if id := q.Get("edit"); id != "" && !q.Has("add") {
			if rt, err = h.svc.OrgRoute(ctx, c.scope, id); err != nil {
				return err
			}
		}
		if o.panel, err = h.orgRoutePanel(c, rt, projects); err != nil {
			return err
		}
	}
	return h.orgAlertsTab(c, http.StatusOK, "routes", o)
}

func (h *Web) saveOrgRoute(c *reqCtx) error {
	if err := c.r.ParseForm(); err != nil {
		return err
	}
	ctx := c.r.Context()
	id := c.r.PathValue("id")
	var cur *domain.Route
	if id != "" {
		var err error
		if cur, err = h.svc.OrgRoute(ctx, c.scope, id); err != nil {
			return err
		}
	}
	projects, err := h.svc.ListProjects(ctx, c.scope)
	if err != nil {
		return err
	}
	p, err := h.orgRoutePanel(c, cur, projects)
	if err != nil {
		return err
	}
	rt := readRouteForm(c, p, cur)
	rt.Projects = c.r.PostForm["projects"]
	for i := range p.ProjectChecks {
		p.ProjectChecks[i].Checked = contains(rt.Projects, p.ProjectChecks[i].Value)
	}
	opts := settingsOpts{panel: p}
	if len(p.Errors) > 0 {
		return h.orgAlertsTab(c, http.StatusUnprocessableEntity, "routes", opts)
	}
	if cur == nil {
		_, err = h.svc.CreateOrgRoute(ctx, c.scope, rt)
	} else {
		_, err = h.svc.UpdateOrgRoute(ctx, c.scope, id, rt)
	}
	if err != nil {
		if applyPanelValidation(p, err) {
			return h.orgAlertsTab(c, http.StatusUnprocessableEntity, "routes", opts)
		}
		return err
	}
	return h.redirect(c, c.orgPath()+"/routes")
}

func (h *Web) deleteOrgRoute(c *reqCtx) error {
	if err := h.svc.DeleteOrgRoute(c.r.Context(), c.scope, c.r.PathValue("id")); err != nil {
		return err
	}
	return h.redirect(c, c.orgPath()+"/routes")
}
