package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/http/web/ui"
	"github.com/w4jnl/vink/internal/service"
)

// Project access on the members tab: roles in one project, beside the
// roles in the whole org above them.

func projectOptions(projects []*domain.Project) []ui.Option {
	out := make([]ui.Option, 0, len(projects))
	for _, p := range projects {
		out = append(out, ui.Option{Value: p.ID, Label: p.Slug})
	}
	return out
}

// joinTarget names what an invite opens: the org, or org / project.
func joinTarget(inv *domain.Invite) string {
	if inv.ProjectSlug == "" {
		return inv.OrgSlug
	}
	return inv.OrgSlug + " / " + inv.ProjectSlug
}

// inProject and fromProject end an audit sentence about one project.
func inProject(e service.AuditEntry) string {
	if p := detailString(e.Detail, "project"); p != "" {
		return " in project " + esc(p)
	}
	return ""
}

func fromProject(e service.AuditEntry) string {
	if p := detailString(e.Detail, "project"); p != "" {
		return " from project " + esc(p)
	}
	return ""
}

func (h *Web) newAccessPanel(c *reqCtx) *accessPanel {
	p := &accessPanel{
		Action: c.orgPath() + "/members/access", CancelPath: c.orgPath() + "/members", CSRF: c.csrf(),
		Values: map[string]string{"acc_role": "viewer"}, Errors: map[string]string{}, Roles: roleOptions(false),
		NameHint: "Someone who has a role in " + c.org.Slug + " or one of its projects.",
	}
	switch h.svc.AuthPolicy(c.r.Context()).AddSource() {
	case "":
	case "oidc":
		p.NameHint = "Exactly as " + h.authn.OIDCDisplayName() + " sends it, like jdoe."
	default:
		p.NameHint = "Exactly as the proxy sends it, like jdoe."
	}
	if h.authn.LocalEnabled() {
		p.InvitePath = c.orgPath() + "/members?invite=1"
	}
	return p
}

func accessKey(userID, projectID string) string { return userID + "/" + projectID }

// projectAccess fills the rows, one per person and project, and counts in
// derived the people who have their only role here from a provider.
func (h *Web) projectAccess(c *reqCtx, d *membersData, members []domain.Member, derived map[string]int, o membersOpts) error {
	list, err := h.svc.ListProjectMembers(c.r.Context(), c.scope)
	if err != nil {
		return err
	}
	inOrg := make(map[string]domain.Role, len(members))
	for _, m := range members {
		inOrg[m.UserID] = m.Role
	}
	people := map[string]bool{}
	for _, m := range list {
		if _, member := inOrg[m.UserID]; !member && !people[m.UserID] {
			derived[m.Source]++
		}
		people[m.UserID] = true
		root := c.orgPath() + "/members/" + m.UserID + "/projects/" + m.ProjectID
		locked := m.Source != "local"
		title := ui.HTML(esc(m.Name()))
		if m.UserID == c.principal.User.ID {
			title += " " + ui.Tag("you")
		}
		sub := h.memberSub(m.Member)
		if role, ok := inOrg[m.UserID]; ok {
			sub += " · " + string(role) + " in every project"
		}
		key := accessKey(m.UserID, m.ProjectID)
		row := memberRow{
			UserID: key, Lead: string(ui.Avatar(m.Name())), TitleHTML: title, Sub: sub, Muted: m.Disabled,
			Cells: []ui.Cell{{Text: m.ProjectSlug, Mono: true}, {HTML: ui.InlineSelect(ui.InlineSelectProps{
				Label: "Role for " + m.Name() + " in " + m.ProjectSlug, Name: "role", Options: roleOptions(false), Value: string(m.Role), Disabled: locked,
				Attrs: ui.Attr("hx-post", root+"/role") + ui.Attr("hx-trigger", "change") + ui.Attr("hx-target", "closest .vk-srow") + ui.Attr("hx-swap", "outerHTML"),
			})}},
			Actions: ui.Button(ui.ButtonProps{Label: "Remove", Disabled: true}),
		}
		if !locked {
			row.Actions = postForm(c, root+"/remove", false, ui.Button(ui.ButtonProps{Label: "Remove", Variant: "danger", Confirm: "Really remove?", Type: "submit"}))
		}
		if msg := o.rowErrors[key]; msg != "" {
			row.Note = ui.Notice("error", "", msg, "")
		}
		d.Access = append(d.Access, row)
	}
	if n := len(people); n > 0 {
		d.AccessCount = strconv.Itoa(n) + " " + plural2(n, "person", "people")
	}
	return nil
}

// addProjectMember gives a person a role in one project by sign-in name.
func (h *Web) addProjectMember(c *reqCtx) error {
	p := h.newAccessPanel(c)
	for _, f := range []string{"acc_name", "acc_project", "acc_role"} {
		p.Values[f] = strings.TrimSpace(c.r.PostFormValue(f))
	}
	ctx := c.r.Context()
	u, err := h.svc.AddProjectMember(ctx, c.scope, p.Values["acc_project"], p.Values["acc_name"], domain.Role(p.Values["acc_role"]))
	if err != nil {
		ve, isValidation := domain.AsValidation(err)
		switch {
		case isValidation:
			for _, fe := range ve.Errors {
				field := "acc_name"
				if fe.Field == "role" {
					field = "acc_role"
				}
				p.Errors[field] = capitalise(fe.Msg) + "."
			}
		case errors.Is(err, domain.ErrConflict):
			p.Errors["acc_name"] = "Has a role in this project already; change it on the row."
		default:
			return err
		}
		return h.membersTab(c, http.StatusUnprocessableEntity, membersOpts{access: p})
	}
	project, err := h.svc.ProjectByID(ctx, p.Values["acc_project"])
	if err != nil {
		return err
	}
	return h.redirect(c, c.orgPath()+"/members?flash="+url.QueryEscape(u.Subject+" is "+p.Values["acc_role"]+" in "+project.Slug+" now."))
}

// setProjectRole saves a role from the row's select and answers with the row.
func (h *Web) setProjectRole(c *reqCtx) error {
	userID, projectID := c.r.PathValue("user"), c.r.PathValue("id")
	status, o := http.StatusOK, membersOpts{}
	key := accessKey(userID, projectID)
	if err := h.svc.SetProjectRole(c.r.Context(), c.scope, userID, projectID, domain.Role(strings.TrimSpace(c.r.PostFormValue("role")))); err != nil {
		ve, ok := domain.AsValidation(err)
		if !ok {
			return err
		}
		msg := capitalise(ve.Errors[0].Msg) + "."
		status, o.rowErrors = http.StatusUnprocessableEntity, map[string]string{key: msg}
		if !c.htmx() {
			o.flash, o.flashTone = msg, "error"
		}
	}
	if !c.htmx() {
		return h.membersTab(c, status, o)
	}
	d, err := h.membersData(c, o)
	if err != nil {
		return err
	}
	for _, row := range d.Access {
		if row.UserID == key {
			return h.render(c, status, "admin", "member-row", row)
		}
	}
	return domain.NotFound("project role")
}

func (h *Web) removeProjectRole(c *reqCtx) error {
	if err := h.svc.RemoveProjectRole(c.r.Context(), c.scope, c.r.PathValue("user"), c.r.PathValue("id")); err != nil {
		if ve, ok := domain.AsValidation(err); ok {
			return h.membersTab(c, http.StatusUnprocessableEntity, membersOpts{flash: capitalise(ve.Errors[0].Msg) + ".", flashTone: "error"})
		}
		return err
	}
	return h.redirect(c, c.orgPath()+"/members?flash="+url.QueryEscape("Project access removed."))
}
