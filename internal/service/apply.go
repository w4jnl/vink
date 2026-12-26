package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/w4jnl/vink/internal/apply"
	"github.com/w4jnl/vink/internal/db"
	"github.com/w4jnl/vink/internal/domain"
)

// ApplyOptions steer an apply.
type ApplyOptions struct {
	// DryRun computes the diff and rolls everything back.
	DryRun bool
	// Prune deletes monitors, channels and routes the file does not name.
	Prune bool
}

var errDryRun = errors.New("dry run")

// Apply brings the project to the file in one transaction and returns
// the diff. Monitor state is never touched; a monitor whose kind changes
// is recreated.
func (s *Service) Apply(ctx context.Context, sc domain.Scope, f *apply.File, o ApplyOptions) (*apply.Diff, error) {
	if err := requireEdit(sc); err != nil {
		return nil, err
	}
	diff := &apply.Diff{DryRun: o.DryRun, Created: []string{}, Updated: []string{}, Recreated: []string{}, Deleted: []string{}, Unchanged: []string{}}
	err := s.db.Tx(ctx, func(q *db.Queries) error {
		tx := s.inTx(q)
		tx.noAudit = true // the apply row below stands for every change inside it
		if err := tx.applyFile(ctx, sc, f, o, diff); err != nil {
			return err
		}
		if o.DryRun {
			return errDryRun
		}
		e := projectEntry(sc, "apply", "vink.yaml", "")
		e.Detail = applyDetail(diff, o.Prune)
		return s.record(ctx, q, sc, e)
	})
	if err != nil && !errors.Is(err, errDryRun) {
		return nil, err
	}
	if !o.DryRun {
		s.log.Info("apply", "project_id", sc.ProjectID, "created", len(diff.Created), "updated", len(diff.Updated), "recreated", len(diff.Recreated), "deleted", len(diff.Deleted), "actor", sc.Actor)
		s.bus.Publish(engineChanged(sc.ProjectID))
	}
	return diff, nil
}

func validation(field, msg string) error {
	return (&domain.ValidationError{Errors: []domain.FieldError{{Field: field, Msg: msg}}}).OrNil()
}

// applyFile brings the project to the file, section by section: channels
// before the routes that name them, and what the file does not name last.
func (s *Service) applyFile(ctx context.Context, sc domain.Scope, f *apply.File, o ApplyOptions, diff *apply.Diff) error {
	if err := s.applyProject(ctx, sc, f.Project, diff); err != nil {
		return err
	}
	channels, staleChannels, err := s.applyChannels(ctx, sc, f.Channels, diff)
	if err != nil {
		return err
	}
	staleRoutes, err := s.applyRoutes(ctx, sc, f.Routes, channels, diff)
	if err != nil {
		return err
	}
	if err := s.applyMaintenance(ctx, sc, f.Maintenance, diff); err != nil {
		return err
	}
	if err := s.applyPages(ctx, sc, f.StatusPages, diff); err != nil {
		return err
	}
	staleMonitors, err := s.applyMonitors(ctx, sc, f.Monitors, diff)
	if err != nil || !o.Prune {
		return err
	}
	return s.prune(ctx, sc, staleMonitors, staleRoutes, staleChannels, diff)
}

func (s *Service) applyProject(ctx context.Context, sc domain.Scope, p *apply.Project, diff *apply.Diff) error {
	project, err := s.Project(ctx, sc)
	if err != nil {
		return err
	}
	if p != nil {
		if p.Slug != "" && p.Slug != project.Slug {
			return validation("project.slug", fmt.Sprintf("the file is for %s, this project is %s", p.Slug, project.Slug))
		}
		name, tz := project.Name, project.Timezone
		if p.Name != "" {
			name = p.Name
		}
		if p.Timezone != "" {
			tz = p.Timezone
		}
		if name != project.Name || tz != project.Timezone {
			if _, err := s.UpdateProject(ctx, sc, name, tz); err != nil {
				return err
			}
			diff.Updated = append(diff.Updated, "project "+project.Slug)
		} else {
			diff.Unchanged = append(diff.Unchanged, "project "+project.Slug)
		}
	}
	return nil
}

// applyChannels also returns the project's channels by name, for the
// routes, and those the file does not name.
func (s *Service) applyChannels(ctx context.Context, sc domain.Scope, file []apply.Channel, diff *apply.Diff) (byName map[string]*domain.Channel, stale []*domain.Channel, err error) {
	channels, err := s.ListChannels(ctx, sc)
	if err != nil {
		return nil, nil, err
	}
	byName = map[string]*domain.Channel{}
	for _, c := range channels {
		byName[c.Name] = c
	}
	keep := map[string]bool{}
	for i, c := range file {
		if c.Name == "" {
			return nil, nil, validation(fmt.Sprintf("channels[%d].name", i), "must not be empty")
		}
		cfg, err := c.ConfigJSON()
		if err != nil {
			return nil, nil, err
		}
		enabled := c.Enabled == nil || *c.Enabled
		want := &domain.Channel{Name: c.Name, Kind: domain.ChannelKind(c.Kind), Config: cfg, Enabled: enabled}
		label := "channel " + c.Name
		keep[c.Name] = true
		if cur, ok := byName[c.Name]; ok {
			if cur.Kind == want.Kind && cur.Enabled == enabled && configMatches(cur.Config, cfg) {
				diff.Unchanged = append(diff.Unchanged, label)
				continue
			}
			if _, err := s.UpdateChannel(ctx, sc, cur.ID, want); err != nil {
				return nil, nil, prefixField(err, fmt.Sprintf("channels[%d].", i))
			}
			diff.Updated = append(diff.Updated, label)
			continue
		}
		created, err := s.CreateChannel(ctx, sc, want)
		if err != nil {
			return nil, nil, prefixField(err, fmt.Sprintf("channels[%d].", i))
		}
		byName[c.Name] = created
		diff.Created = append(diff.Created, label)
	}
	for _, c := range channels {
		if !keep[c.Name] {
			stale = append(stale, c)
		}
	}
	return byName, stale, nil
}

// applyRoutes returns the routes the file does not name; channels are the
// project's by name.
func (s *Service) applyRoutes(ctx context.Context, sc domain.Scope, file []apply.Route, channels map[string]*domain.Channel, diff *apply.Diff) (stale []*domain.Route, err error) {
	routes, err := s.ListRoutes(ctx, sc)
	if err != nil {
		return nil, err
	}
	byKey := map[string]*domain.Route{}
	for _, r := range routes {
		byKey[routeKey(r.MatchTags, r.ChannelNames())] = r
	}
	keep := map[string]bool{}
	for i, r := range file {
		ids := make([]string, 0, len(r.Channels))
		for _, name := range r.Channels {
			ch, ok := channels[name]
			if !ok {
				return nil, validation(fmt.Sprintf("routes[%d].channels", i), "unknown channel "+name)
			}
			ids = append(ids, ch.ID)
		}
		on := r.On
		if len(on) == 0 {
			on = []domain.State{domain.StateDown, domain.StateUp}
		}
		want := &domain.Route{MatchTags: domain.NormalizeTags(r.MatchTags), ChannelIDs: ids, On: on, RepeatEvery: r.RepeatEvery.Std(), Priority: r.Priority}
		key := routeKey(want.MatchTags, r.Channels)
		label := "route " + routeLabel(want.MatchTags, r.Channels)
		keep[key] = true
		if cur, ok := byKey[key]; ok {
			if sameStates(cur.On, on) && cur.RepeatEvery == want.RepeatEvery && cur.Priority == want.Priority {
				diff.Unchanged = append(diff.Unchanged, label)
				continue
			}
			if _, err := s.UpdateRoute(ctx, sc, cur.ID, want); err != nil {
				return nil, prefixField(err, fmt.Sprintf("routes[%d].", i))
			}
			diff.Updated = append(diff.Updated, label)
			continue
		}
		if _, err := s.CreateRoute(ctx, sc, want); err != nil {
			return nil, prefixField(err, fmt.Sprintf("routes[%d].", i))
		}
		diff.Created = append(diff.Created, label)
	}
	for _, r := range routes {
		if !keep[routeKey(r.MatchTags, r.ChannelNames())] {
			stale = append(stale, r)
		}
	}
	return stale, nil
}

func (s *Service) applyMaintenance(ctx context.Context, sc domain.Scope, file []apply.Maintenance, diff *apply.Diff) error {
	windows, err := s.ListMaintenance(ctx, sc)
	if err != nil {
		return err
	}
	byName := map[string]*domain.Maintenance{}
	for _, w := range windows {
		byName[w.Name] = w
	}
	for i, m := range file {
		want, err := m.ToDomain()
		if err != nil {
			return prefixField(err, fmt.Sprintf("maintenance[%d].", i))
		}
		label := "maintenance " + m.Name
		if cur, ok := byName[m.Name]; ok {
			if want.Timezone == "" {
				want.Timezone = cur.Timezone
			}
			probe := *want
			probe.Normalize()
			if sameWindow(cur, &probe) {
				diff.Unchanged = append(diff.Unchanged, label)
				continue
			}
			if _, err := s.UpdateMaintenance(ctx, sc, cur.ID, want); err != nil {
				return prefixField(err, fmt.Sprintf("maintenance[%d].", i))
			}
			diff.Updated = append(diff.Updated, label)
			continue
		}
		if _, err := s.CreateMaintenance(ctx, sc, want); err != nil {
			return prefixField(err, fmt.Sprintf("maintenance[%d].", i))
		}
		diff.Created = append(diff.Created, label)
	}
	return nil
}

func (s *Service) applyPages(ctx context.Context, sc domain.Scope, file []apply.StatusPage, diff *apply.Diff) error {
	pages, err := s.ListStatusPages(ctx, sc)
	if err != nil {
		return err
	}
	bySlug := map[string]*domain.StatusPage{}
	for _, p := range pages {
		bySlug[p.Slug] = p
	}
	for i, p := range file {
		want, password := p.ToDomain()
		want.OrgID, want.ProjectID = sc.OrgID, sc.ProjectID // the owner decides the defaults
		want.Normalize()
		label := "page " + want.Slug
		if cur, ok := bySlug[want.Slug]; ok {
			same := cur.Title == want.Title && sameTags(cur.MatchTags, want.MatchTags) && cur.CustomDomain == want.CustomDomain && cur.Public == want.Public &&
				cur.Incidents == want.Incidents
			if same && password == "" {
				diff.Unchanged = append(diff.Unchanged, label)
				continue
			}
			if _, err := s.UpdateStatusPage(ctx, sc, cur.Slug, want, password); err != nil {
				return prefixField(err, fmt.Sprintf("status_pages[%d].", i))
			}
			diff.Updated = append(diff.Updated, label)
			continue
		}
		if _, err := s.CreateStatusPage(ctx, sc, want, password); err != nil {
			return prefixField(err, fmt.Sprintf("status_pages[%d].", i))
		}
		diff.Created = append(diff.Created, label)
	}
	return nil
}

// applyMonitors returns the monitors the file does not name.
func (s *Service) applyMonitors(ctx context.Context, sc domain.Scope, file []apply.Monitor, diff *apply.Diff) (stale []*domain.Monitor, err error) {
	monitors, err := s.ListMonitors(ctx, sc, MonitorFilter{})
	if err != nil {
		return nil, err
	}
	bySlug := map[string]*domain.Monitor{}
	for _, m := range monitors {
		bySlug[m.Slug] = m
	}
	keep := map[string]bool{}
	for i, m := range file {
		want := m.ToDomain()
		want.Slug = strings.TrimSpace(want.Slug)
		if want.Name == "" {
			want.Name = want.Slug
		}
		label := "monitor " + want.Slug
		keep[want.Slug] = true
		cur, ok := bySlug[want.Slug]
		switch {
		case ok && cur.Kind != want.Kind:
			if err := s.DeleteMonitor(ctx, sc, cur.Slug); err != nil {
				return nil, err
			}
			if _, err := s.CreateMonitor(ctx, sc, want); err != nil {
				return nil, prefixField(err, fmt.Sprintf("monitors[%d].", i))
			}
			diff.Recreated = append(diff.Recreated, label)
		case ok:
			probe := *want
			probe.Normalize()
			if sameMonitor(cur, &probe) {
				diff.Unchanged = append(diff.Unchanged, label)
				continue
			}
			if _, err := s.UpdateMonitor(ctx, sc, cur.Slug, want); err != nil {
				return nil, prefixField(err, fmt.Sprintf("monitors[%d].", i))
			}
			diff.Updated = append(diff.Updated, label)
		default:
			if _, err := s.CreateMonitor(ctx, sc, want); err != nil {
				return nil, prefixField(err, fmt.Sprintf("monitors[%d].", i))
			}
			diff.Created = append(diff.Created, label)
		}
	}
	for _, m := range monitors {
		if !keep[m.Slug] {
			stale = append(stale, m)
		}
	}
	return stale, nil
}

// prune deletes what the file does not name. A route or channel that is
// already gone is no error.
func (s *Service) prune(ctx context.Context, sc domain.Scope, monitors []*domain.Monitor, routes []*domain.Route, channels []*domain.Channel, diff *apply.Diff) error {
	for _, m := range monitors {
		if err := s.DeleteMonitor(ctx, sc, m.Slug); err != nil {
			return err
		}
		diff.Deleted = append(diff.Deleted, "monitor "+m.Slug)
	}
	for _, r := range routes {
		if err := s.DeleteRoute(ctx, sc, r.ID); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		diff.Deleted = append(diff.Deleted, "route "+routeLabel(r.MatchTags, r.ChannelNames()))
	}
	for _, c := range channels {
		if err := s.DeleteChannel(ctx, sc, c.ID); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		diff.Deleted = append(diff.Deleted, "channel "+c.Name)
	}
	return nil
}

// prefixField names the list entry a validation error belongs to.
func prefixField(err error, prefix string) error {
	ve, ok := domain.AsValidation(err)
	if !ok {
		return err
	}
	out := &domain.ValidationError{}
	for _, fe := range ve.Errors {
		out.Errors = append(out.Errors, domain.FieldError{Field: prefix + fe.Field, Msg: fe.Msg})
	}
	return out.OrNil()
}

// configMatches compares a stored config with the file's: *** in the
// file keeps a secret, and every stored key must be named.
func configMatches(stored, file json.RawMessage) bool {
	var s, f map[string]any
	if json.Unmarshal(stored, &s) != nil || json.Unmarshal(file, &f) != nil {
		return false
	}
	for k, v := range f {
		if v == "***" {
			continue
		}
		if !reflect.DeepEqual(s[k], v) {
			return false
		}
	}
	for k := range s {
		if _, ok := f[k]; !ok {
			return false
		}
	}
	return true
}

func routeKey(tags, channels []string) string {
	t := append([]string(nil), domain.NormalizeTags(tags)...)
	c := append([]string(nil), channels...)
	sort.Strings(t)
	sort.Strings(c)
	return strings.Join(t, ",") + "|" + strings.Join(c, ",")
}

func routeLabel(tags, channels []string) string {
	t := "*"
	if len(tags) > 0 {
		t = strings.Join(tags, ",")
	}
	return t + " → " + strings.Join(channels, ", ")
}

func sameStates(a, b []domain.State) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[domain.State]bool{}
	for _, s := range a {
		seen[s] = true
	}
	for _, s := range b {
		if !seen[s] {
			return false
		}
	}
	return true
}

func sameWindow(a, b *domain.Maintenance) bool {
	if a.Weekly != b.Weekly || a.Timezone != b.Timezone || !sameTags(a.MatchTags, b.MatchTags) {
		return false
	}
	if a.Weekly {
		return reflect.DeepEqual(a.Days, b.Days) && a.From == b.From && a.To == b.To
	}
	return timesEqual(a.StartsAt, b.StartsAt) && timesEqual(a.EndsAt, b.EndsAt)
}

func sameTags(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameMonitor(cur, want *domain.Monitor) bool {
	if cur.Name != want.Name || !sameTags(cur.Tags, want.Tags) {
		return false
	}
	a, err1 := cur.SpecJSON()
	b, err2 := want.SpecJSON()
	if err1 != nil || err2 != nil {
		return false
	}
	var ma, mb any
	_ = json.Unmarshal(a, &ma)
	_ = json.Unmarshal(b, &mb)
	return reflect.DeepEqual(ma, mb)
}

// Export writes the project in the apply file's form. Secrets are
// redacted unless asked for by someone who may edit.
func (s *Service) Export(ctx context.Context, sc domain.Scope, secrets bool) (*apply.File, error) {
	if err := requireProject(sc); err != nil {
		return nil, err
	}
	if secrets && !sc.CanEdit() {
		return nil, domain.ErrForbidden
	}
	project, err := s.Project(ctx, sc)
	if err != nil {
		return nil, err
	}
	f := &apply.File{Version: 1, Project: &apply.Project{Slug: project.Slug, Name: project.Name, Timezone: project.Timezone}}
	channels, err := s.ListChannels(ctx, sc)
	if err != nil {
		return nil, err
	}
	for _, c := range channels {
		f.Channels = append(f.Channels, channelEntry(c, secrets))
	}
	routes, err := s.ListRoutes(ctx, sc)
	if err != nil {
		return nil, err
	}
	for _, r := range routes {
		f.Routes = append(f.Routes, apply.Route{MatchTags: r.MatchTags, Channels: r.ChannelNames(), On: r.On, RepeatEvery: domain.Duration(r.RepeatEvery), Priority: r.Priority})
	}
	windows, err := s.ListMaintenance(ctx, sc)
	if err != nil {
		return nil, err
	}
	for _, w := range windows {
		f.Maintenance = append(f.Maintenance, apply.MaintenanceFrom(w))
	}
	monitors, err := s.ListMonitors(ctx, sc, MonitorFilter{})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(monitors, func(i, j int) bool { return monitors[i].Slug < monitors[j].Slug })
	for _, m := range monitors {
		if !sc.CanEdit() {
			m = m.Redacted()
		}
		f.Monitors = append(f.Monitors, apply.MonitorFrom(m))
	}
	pages, err := s.ListStatusPages(ctx, sc)
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		f.StatusPages = append(f.StatusPages, pageEntry(p, nil))
	}
	return f, nil
}

// channelEntry is a channel as an apply file writes it, secrets redacted
// unless asked for.
func channelEntry(c *domain.Channel, secrets bool) apply.Channel {
	cfg := c.Config
	if !secrets {
		cfg = RedactConfig(c.Kind, c.Config)
	}
	var m map[string]any
	_ = json.Unmarshal(cfg, &m)
	ch := apply.Channel{Name: c.Name, Kind: string(c.Kind), Config: m}
	if !c.Enabled {
		off := false
		ch.Enabled = &off
	}
	return ch
}

// pageEntry is a page as an apply file writes it; projectSlugs names an
// org page's projects. Only non-default incidents and grouping are written.
func pageEntry(p *domain.StatusPage, projectSlugs map[string]string) apply.StatusPage {
	sp := apply.StatusPage{Slug: p.Slug, Title: p.Title, MatchTags: p.MatchTags, CustomDomain: p.CustomDomain}
	if !p.Public {
		private := false
		sp.Public = &private
	}
	if p.Incidents != "" && p.Incidents != domain.IncidentsOpen {
		sp.Incidents = p.Incidents
	}
	if p.IsOrg() {
		if p.GroupBy != domain.GroupByProject {
			sp.GroupBy = p.GroupBy
		}
		for _, id := range p.Projects {
			if slug, ok := projectSlugs[id]; ok {
				sp.Projects = append(sp.Projects, slug)
			}
		}
	}
	return sp
}

func timesEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// requireOrgFile says who may export or apply a whole org: an org key, or
// a person who administers the org. A project key never acts for the org.
func requireOrgFile(sc domain.Scope) error {
	switch {
	case sc.OrgID == "":
		return domain.ErrForbidden
	case sc.IsKey():
		if !sc.IsOrgKey() {
			return domain.ErrForbidden
		}
		return nil
	case !sc.InstanceAdmin && !sc.CanAdminOrg():
		return domain.ErrForbidden
	}
	return nil
}

// ExportOrg writes every project of the org as one file; secrets need
// write access, as for a project export.
func (s *Service) ExportOrg(ctx context.Context, sc domain.Scope, secrets bool) (*apply.OrgFile, error) {
	if err := requireOrgFile(sc); err != nil {
		return nil, err
	}
	if secrets && !sc.CanEdit() {
		return nil, domain.ErrForbidden
	}
	org, err := s.OrgByID(ctx, sc.OrgID)
	if err != nil {
		return nil, err
	}
	projects, err := s.ListProjects(ctx, sc)
	if err != nil {
		return nil, err
	}
	out := &apply.OrgFile{Version: 1, Org: org.Slug, Projects: []apply.ProjectEntry{}}
	for _, p := range projects {
		psc := sc
		psc.ProjectID = p.ID
		f, err := s.Export(ctx, psc, secrets)
		if err != nil {
			return nil, err
		}
		out.Projects = append(out.Projects, apply.EntryFrom(f))
	}
	pages, err := s.listOrgPagesForFile(ctx, sc)
	if err != nil {
		return nil, err
	}
	slugs := make(map[string]string, len(projects))
	for _, p := range projects {
		slugs[p.ID] = p.Slug
	}
	for _, p := range pages {
		out.StatusPages = append(out.StatusPages, pageEntry(p, slugs))
	}
	channels, routes, err := s.listOrgAlertsForFile(ctx, sc)
	if err != nil {
		return nil, err
	}
	for _, c := range channels {
		out.Channels = append(out.Channels, channelEntry(c, secrets))
	}
	for _, r := range routes {
		out.Routes = append(out.Routes, orgRouteEntry(r, slugs))
	}
	return out, nil
}

// listOrgAlertsForFile lists the org's own channels and routes for an
// export or apply: an org key reads them as an admin does.
func (s *Service) listOrgAlertsForFile(ctx context.Context, sc domain.Scope) ([]*domain.Channel, []*domain.Route, error) {
	q := s.db.Read()
	rows, err := q.ListOrgChannels(ctx, sc.OrgID)
	if err != nil {
		return nil, nil, err
	}
	channels := make([]*domain.Channel, 0, len(rows))
	for _, r := range rows {
		c, err := s.channelFromRow(r)
		if err != nil {
			return nil, nil, err
		}
		channels = append(channels, c)
	}
	routes, err := s.listOrgRoutes(ctx, q, sc.OrgID)
	if err != nil {
		return nil, nil, err
	}
	return channels, routes, nil
}

// listOrgPagesForFile lists the org's own pages for an export: an org
// key reads them as an admin does.
func (s *Service) listOrgPagesForFile(ctx context.Context, sc domain.Scope) ([]*domain.StatusPage, error) {
	rows, err := s.db.Read().ListOrgStatusPages(ctx, sc.OrgID)
	if err != nil {
		return nil, err
	}
	out := make([]*domain.StatusPage, 0, len(rows))
	for _, r := range rows {
		out = append(out, statusPageFromRow(r))
	}
	return out, nil
}

// applyOrgPages creates or updates the org's own pages the file names,
// inside the org apply's transaction (so projects it just created count).
// It never deletes a page.
func (s *Service) applyOrgPages(ctx context.Context, sc domain.Scope, pages []apply.StatusPage, diff *apply.Diff) error {
	projects, err := s.ListProjects(ctx, sc)
	if err != nil {
		return err
	}
	ids := make(map[string]string, len(projects))
	for _, p := range projects {
		ids[p.Slug] = p.ID
	}
	current, err := s.listOrgPagesForFile(ctx, sc)
	if err != nil {
		return err
	}
	bySlug := make(map[string]*domain.StatusPage, len(current))
	for _, p := range current {
		bySlug[p.Slug] = p
	}
	for i, p := range pages {
		want, password := p.ToDomain()
		want.OrgID, want.ProjectID = sc.OrgID, ""
		for _, slug := range p.Projects {
			id, ok := ids[slug]
			if !ok {
				return validation(fmt.Sprintf("status_pages[%d].projects", i), "no project "+slug+" in this org")
			}
			want.Projects = append(want.Projects, id)
		}
		want.Normalize()
		label := "page " + want.Slug
		if cur, ok := bySlug[want.Slug]; ok {
			same := cur.Title == want.Title && sameTags(cur.MatchTags, want.MatchTags) && slices.Equal(cur.Projects, want.Projects) &&
				cur.GroupBy == want.GroupBy && cur.Incidents == want.Incidents && cur.CustomDomain == want.CustomDomain && cur.Public == want.Public
			if same && password == "" {
				diff.Unchanged = append(diff.Unchanged, label)
				continue
			}
			if _, err := s.UpdateOrgStatusPage(ctx, sc, cur.Slug, want, password); err != nil {
				return prefixField(err, fmt.Sprintf("status_pages[%d].", i))
			}
			diff.Updated = append(diff.Updated, label)
			continue
		}
		if _, err := s.CreateOrgStatusPage(ctx, sc, want, password); err != nil {
			return prefixField(err, fmt.Sprintf("status_pages[%d].", i))
		}
		diff.Created = append(diff.Created, label)
	}
	return nil
}

// applyOrgAlerts brings the org's own channels and routes to the file,
// inside the org apply's transaction. As in a project file, what the file
// does not name is deleted only with prune; a file with neither a channels
// nor a routes key leaves the org's alerting alone.
func (s *Service) applyOrgAlerts(ctx context.Context, sc domain.Scope, f *apply.OrgFile, prune bool, diff *apply.Diff) error {
	projects, err := s.ListProjects(ctx, sc)
	if err != nil {
		return err
	}
	projectIDs := make(map[string]string, len(projects))
	for _, p := range projects {
		projectIDs[p.Slug] = p.ID
	}
	channels, routes, err := s.listOrgAlertsForFile(ctx, sc)
	if err != nil {
		return err
	}
	byName := map[string]*domain.Channel{}
	for _, c := range channels {
		byName[c.Name] = c
	}
	keep := map[string]bool{}
	for i, c := range f.Channels {
		if c.Name == "" {
			return validation(fmt.Sprintf("channels[%d].name", i), "must not be empty")
		}
		cfg, err := c.ConfigJSON()
		if err != nil {
			return err
		}
		enabled := c.Enabled == nil || *c.Enabled
		want := &domain.Channel{Name: c.Name, Kind: domain.ChannelKind(c.Kind), Config: cfg, Enabled: enabled}
		label := "channel " + c.Name
		keep[c.Name] = true
		if cur, ok := byName[c.Name]; ok {
			if cur.Kind == want.Kind && cur.Enabled == enabled && configMatches(cur.Config, cfg) {
				diff.Unchanged = append(diff.Unchanged, label)
				continue
			}
			if _, err := s.UpdateOrgChannel(ctx, sc, cur.ID, want); err != nil {
				return prefixField(err, fmt.Sprintf("channels[%d].", i))
			}
			diff.Updated = append(diff.Updated, label)
			continue
		}
		created, err := s.CreateOrgChannel(ctx, sc, want)
		if err != nil {
			return prefixField(err, fmt.Sprintf("channels[%d].", i))
		}
		byName[c.Name] = created
		diff.Created = append(diff.Created, label)
	}
	byKey := map[string]*domain.Route{}
	for _, r := range routes {
		byKey[routeKey(r.MatchTags, r.ChannelNames())] = r
	}
	keepRoutes := map[string]bool{}
	for i, r := range f.Routes {
		ids := make([]string, 0, len(r.Channels))
		for _, name := range r.Channels {
			ch, ok := byName[name]
			if !ok {
				return validation(fmt.Sprintf("routes[%d].channels", i), "unknown channel "+name)
			}
			ids = append(ids, ch.ID)
		}
		covered := make([]string, 0, len(r.Projects))
		for _, slug := range r.Projects {
			id, ok := projectIDs[slug]
			if !ok {
				return validation(fmt.Sprintf("routes[%d].projects", i), "no project "+slug+" in this org")
			}
			covered = append(covered, id)
		}
		covered = uniqueIDs(covered)
		sort.Strings(covered)
		on := r.On
		if len(on) == 0 {
			on = []domain.State{domain.StateDown, domain.StateUp}
		}
		want := &domain.Route{Projects: covered, MatchTags: domain.NormalizeTags(r.MatchTags), ChannelIDs: ids, On: on, RepeatEvery: r.RepeatEvery.Std(), Priority: r.Priority}
		key := routeKey(want.MatchTags, r.Channels)
		label := "route " + routeLabel(want.MatchTags, r.Channels)
		keepRoutes[key] = true
		if cur, ok := byKey[key]; ok {
			if sameStates(cur.On, on) && cur.RepeatEvery == want.RepeatEvery && cur.Priority == want.Priority && slices.Equal(cur.Projects, covered) {
				diff.Unchanged = append(diff.Unchanged, label)
				continue
			}
			if _, err := s.UpdateOrgRoute(ctx, sc, cur.ID, want); err != nil {
				return prefixField(err, fmt.Sprintf("routes[%d].", i))
			}
			diff.Updated = append(diff.Updated, label)
			continue
		}
		if _, err := s.CreateOrgRoute(ctx, sc, want); err != nil {
			return prefixField(err, fmt.Sprintf("routes[%d].", i))
		}
		diff.Created = append(diff.Created, label)
	}
	if !prune {
		return nil
	}
	for _, r := range routes {
		if !keepRoutes[routeKey(r.MatchTags, r.ChannelNames())] {
			if err := s.DeleteOrgRoute(ctx, sc, r.ID); err != nil && !errors.Is(err, domain.ErrNotFound) {
				return err
			}
			diff.Deleted = append(diff.Deleted, "route "+routeLabel(r.MatchTags, r.ChannelNames()))
		}
	}
	for _, c := range channels {
		if !keep[c.Name] {
			if err := s.DeleteOrgChannel(ctx, sc, c.ID); err != nil && !errors.Is(err, domain.ErrNotFound) {
				return err
			}
			diff.Deleted = append(diff.Deleted, "channel "+c.Name)
		}
	}
	return nil
}

// orgLevel joins the org's own diffs into one, for its audit row.
func orgLevel(parts ...*apply.Diff) *apply.Diff {
	out := &apply.Diff{}
	for _, d := range parts {
		if d == nil {
			continue
		}
		out.Created = append(out.Created, d.Created...)
		out.Updated = append(out.Updated, d.Updated...)
		out.Recreated = append(out.Recreated, d.Recreated...)
		out.Deleted = append(out.Deleted, d.Deleted...)
		out.Unchanged = append(out.Unchanged, d.Unchanged...)
	}
	return out
}

// ApplyOrg brings every project named in the file to it, in one
// transaction: a project that does not exist is created, projects the
// file does not name are left alone, and no project is ever deleted.
func (s *Service) ApplyOrg(ctx context.Context, sc domain.Scope, f *apply.OrgFile, o ApplyOptions) (*apply.OrgDiff, error) {
	if err := requireOrgFile(sc); err != nil {
		return nil, err
	}
	if !sc.CanEdit() {
		return nil, domain.ErrForbidden
	}
	org, err := s.OrgByID(ctx, sc.OrgID)
	if err != nil {
		return nil, err
	}
	if f.Org != "" && f.Org != org.Slug {
		return nil, validation("org", fmt.Sprintf("the file is for %s, this org is %s", f.Org, org.Slug))
	}
	seen := map[string]bool{}
	for i, e := range f.Projects {
		if !domain.ValidSlug(e.Slug) {
			return nil, validation(fmt.Sprintf("projects[%d].slug", i), "must be lowercase letters, digits and dashes")
		}
		if seen[e.Slug] {
			return nil, validation(fmt.Sprintf("projects[%d].slug", i), e.Slug+" is listed twice")
		}
		seen[e.Slug] = true
	}
	diff := &apply.OrgDiff{DryRun: o.DryRun, Org: org.Slug, Projects: []apply.ProjectDiff{}}
	var touched []string
	err = s.db.Tx(ctx, func(q *db.Queries) error {
		tx := s.inTx(q)
		tx.noAudit = true // one apply row per project stands for the changes inside it
		for i, e := range f.Projects {
			project, err := tx.ProjectBySlug(ctx, sc.OrgID, e.Slug)
			created := false
			if errors.Is(err, domain.ErrNotFound) {
				name, tz := e.Name, e.Timezone
				if tz == "" {
					tz = "UTC"
				}
				project, err = tx.CreateProject(ctx, sc, sc.OrgID, e.Slug, name, tz)
				created = true
			}
			if err != nil {
				return prefixField(err, fmt.Sprintf("projects[%d].", i))
			}
			psc := sc
			psc.ProjectID = project.ID
			pd := apply.ProjectDiff{Slug: e.Slug, Created: created, Diff: apply.Diff{DryRun: o.DryRun, Created: []string{}, Updated: []string{}, Recreated: []string{}, Deleted: []string{}, Unchanged: []string{}}}
			if err := tx.applyFile(ctx, psc, e.File(), o, &pd.Diff); err != nil {
				return prefixField(err, fmt.Sprintf("projects[%d].", i))
			}
			diff.Projects = append(diff.Projects, pd)
			touched = append(touched, project.ID)
			if !o.DryRun {
				entry := projectEntry(psc, "apply", "org file", "")
				entry.Detail = applyDetail(&pd.Diff, o.Prune)
				entry.Detail["project_created"] = created
				if err := s.record(ctx, q, psc, entry); err != nil {
					return err
				}
			}
		}
		// the org's own pages and alerting, after the projects they may name
		if len(f.StatusPages) > 0 {
			pages := apply.Diff{DryRun: o.DryRun, Created: []string{}, Updated: []string{}, Recreated: []string{}, Deleted: []string{}, Unchanged: []string{}}
			if err := tx.applyOrgPages(ctx, sc, f.StatusPages, &pages); err != nil {
				return err
			}
			diff.StatusPages = &pages
		}
		if f.Channels != nil || f.Routes != nil {
			alerts := apply.Diff{DryRun: o.DryRun, Created: []string{}, Updated: []string{}, Recreated: []string{}, Deleted: []string{}, Unchanged: []string{}}
			if err := tx.applyOrgAlerts(ctx, sc, f, o.Prune, &alerts); err != nil {
				return err
			}
			diff.Alerts = &alerts
		}
		if own := orgLevel(diff.StatusPages, diff.Alerts); !o.DryRun && own.Changes() > 0 {
			entry := orgEntry(sc.OrgID, "apply", "org file", "")
			entry.Detail = applyDetail(own, o.Prune)
			if err := s.record(ctx, q, sc, entry); err != nil {
				return err
			}
		}
		if o.DryRun {
			return errDryRun
		}
		return nil
	})
	if err != nil && !errors.Is(err, errDryRun) {
		return nil, err
	}
	if !o.DryRun {
		s.log.Info("apply org", "org_id", sc.OrgID, "projects", len(diff.Projects), "changes", diff.Changes(), "actor", sc.Actor)
		for _, id := range touched {
			s.bus.Publish(engineChanged(id))
		}
	}
	return diff, nil
}

// applyDetail is what the audit row keeps of an apply: the counts.
func applyDetail(d *apply.Diff, prune bool) map[string]any {
	return map[string]any{"created": len(d.Created), "updated": len(d.Updated), "recreated": len(d.Recreated), "deleted": len(d.Deleted), "unchanged": len(d.Unchanged), "prune": prune}
}
