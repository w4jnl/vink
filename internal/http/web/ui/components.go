// Package ui renders the design system's components as HTML. Each function
// produces exactly the markup the matching function in
// docs/design-system/components/bundle.js returns for the same props;
// golden tests keep them equal. Values are escaped here, so the results
// are safe to place in templates as template.HTML.
package ui

import (
	"html/template"
	"regexp"
	"strconv"
	"strings"
)

// HTML is a fragment that is already escaped.
type HTML = template.HTML

// esc escapes exactly the five characters bundle.js escapes.
func esc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;").Replace(s)
}

var states = map[string]bool{"up": true, "late": true, "down": true, "paused": true, "new": true}

// st normalises a state word; unknown states render as new.
func st(s string) string {
	if states[s] {
		return s
	}
	return "new"
}

// Attr renders one extra attribute, escaped, with a leading space.
func Attr(name, value string) string {
	return " " + name + `="` + esc(value) + `"`
}

// Glyph is the state shape: disc, half disc, diamond, two bars, dashed ring.
func Glyph(state, extra string) HTML {
	cls := "vk-glyph vk-glyph--" + st(state)
	if extra != "" {
		cls += " " + extra
	}
	return HTML(`<i class="` + cls + `" aria-hidden="true"></i>`)
}

// StateBadgeProps: shape + colour + word for one state.
type StateBadgeProps struct {
	State string
	Pill  bool
	Label string
	Since string
}

// StateBadge renders the state as glyph, colour and word.
func StateBadge(p StateBadgeProps) HTML {
	s := st(p.State)
	var b strings.Builder
	b.WriteString(`<span class="vk-state vk-state--` + s)
	if p.Pill {
		b.WriteString(" vk-state--pill")
	}
	b.WriteString(`">`)
	b.WriteString(string(Glyph(s, "")))
	label := p.Label
	if label == "" {
		label = s
	}
	b.WriteString(esc(label))
	if p.Since != "" {
		b.WriteString(` <span class="vk-state__since">` + esc(p.Since) + `</span>`)
	}
	b.WriteString("</span>")
	return HTML(b.String())
}

// ButtonProps: a 32px action.
type ButtonProps struct {
	Label    string
	Variant  string // quiet (default), primary, danger
	Confirm  string
	Disabled bool
	// Href renders an anchor styled as a button.
	Href string
	// Type is button (default) or submit.
	Type string
	// Block fills the width.
	Block bool
	// Attrs are extra attributes rendered as given (use Attr).
	Attrs string
}

// Button renders a button, or an anchor when Href is set.
func Button(p ButtonProps) HTML {
	v := p.Variant
	if v == "" {
		v = "quiet"
	}
	cls := "vk-btn"
	if v != "quiet" {
		cls += " vk-btn--" + esc(v)
	}
	if p.Block {
		cls += " vk-btn--block"
	}
	if p.Href != "" {
		return HTML(`<a class="` + cls + `" href="` + esc(p.Href) + `"` + p.Attrs + `>` + esc(p.Label) + `</a>`)
	}
	typ := "button"
	if p.Type == "submit" {
		typ = "submit"
	}
	var b strings.Builder
	b.WriteString(`<button type="` + typ + `" class="` + cls + `"`)
	if p.Confirm != "" {
		b.WriteString(` data-confirm="` + esc(p.Confirm) + `"`)
	}
	if p.Disabled {
		b.WriteString(" disabled")
	}
	b.WriteString(p.Attrs)
	b.WriteString(">" + esc(p.Label) + "</button>")
	return HTML(b.String())
}

// ChipProps: a filter toggle.
type ChipProps struct {
	Label   string
	Count   *int
	Pressed bool
	State   string
	Type    string
	Attrs   string
}

// Count returns a pointer for ChipProps.Count.
func Count(n int) *int { return &n }

// Chip renders a filter chip.
func Chip(p ChipProps) HTML {
	typ := p.Type
	if typ == "" {
		typ = "button"
	}
	var b strings.Builder
	b.WriteString(`<button type="` + esc(typ) + `" class="vk-chip" aria-pressed="` + strconv.FormatBool(p.Pressed) + `"`)
	b.WriteString(p.Attrs)
	b.WriteString(">")
	if p.State != "" {
		b.WriteString(string(Glyph(p.State, "")))
	}
	b.WriteString(esc(p.Label))
	if p.Count != nil {
		b.WriteString(`<span class="vk-chip__n">` + strconv.Itoa(*p.Count) + `</span>`)
	}
	b.WriteString("</button>")
	return HTML(b.String())
}

// ObsRowProps is one observation or state change in a monitor's list.
// A row with facts, a cut message or a body opens in place like AuditRow.
type ObsRowProps struct {
	// ID tells the rows apart when a poll morphs the list, so an open one
	// stays open.
	ID                                    string
	State, Clock, Abs, Text, Title, Right string
	// BodyHref is the body as text; BodyLoad the partial that replaces the
	// placeholder with the body once the panel scrolls into view.
	BodyHref, BodyLoad string
	Message            string
	Facts              [][2]string
	Open               bool
}

// ObsRow renders the row grid: glyph, clock, text, right cell. With
// something more to show it is a details element whose summary is the row.
func ObsRow(p ObsRowProps) HTML {
	right := esc(p.Right)
	if p.BodyHref != "" {
		if right != "" {
			right += " · "
		}
		right += "body"
	}
	var sum strings.Builder
	sum.WriteString(string(Glyph(p.State, "")))
	sum.WriteString(`<span title="` + esc(p.Abs) + `">` + esc(p.Clock) + `</span><span`)
	if p.Title != "" {
		sum.WriteString(` title="` + esc(p.Title) + `"`)
	}
	sum.WriteString(`>` + esc(p.Text) + `</span><span>` + right + `</span>`)
	var body strings.Builder
	if p.Message != "" {
		body.WriteString(`<p class="vk-obsrow__msg">` + esc(p.Message) + `</p>`)
	}
	if len(p.Facts) > 0 {
		body.WriteString(`<dl class="vk-kv">`)
		for _, f := range p.Facts {
			body.WriteString(`<dt>` + esc(f[0]) + `</dt><dd>` + esc(f[1]) + `</dd>`)
		}
		body.WriteString(`</dl>`)
	}
	if p.BodyHref != "" {
		body.WriteString(`<div class="vk-codebox"`)
		if p.BodyLoad != "" {
			body.WriteString(` hx-get="` + esc(p.BodyLoad) + `" hx-trigger="revealed" hx-swap="outerHTML"`)
		}
		body.WriteString(`><pre class="vk-code"><a class="vk-link" href="` + esc(p.BodyHref) + `">Open the body as text</a></pre></div>`)
	}
	id := ""
	if p.ID != "" {
		id = Attr("id", p.ID)
	}
	if body.Len() == 0 {
		return HTML(`<div class="vk-obs"` + id + `>` + sum.String() + `</div>`)
	}
	open := ""
	if p.Open {
		open = " open"
	}
	return HTML(`<details class="vk-obsrow"` + id + open + `><summary class="vk-obs">` + sum.String() + `</summary><div class="vk-obsrow__body">` + body.String() + `</div></details>`)
}

// Tag renders a monitor tag.
func Tag(label string) HTML {
	return HTML(`<span class="vk-tag">` + esc(label) + `</span>`)
}

var kinds = map[string]string{
	"heartbeat": `<path d="M1.5 9 H4.4 L6.4 4 L9.4 12.5 L11.1 8 H14.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" fill="none"/>`,
	"http":      `<g stroke="currentColor" stroke-width="1.5" fill="none"><circle cx="8" cy="8" r="5.75"/><ellipse cx="8" cy="8" rx="2.4" ry="5.75"/><path d="M2.4 8 H13.6" stroke-linecap="round"/></g>`,
	"tcp":       `<g stroke="currentColor" stroke-width="1.5" fill="none" stroke-linecap="round"><circle cx="3.6" cy="8" r="1.9"/><circle cx="12.4" cy="8" r="1.9"/><path d="M5.6 8 H10.4"/></g>`,
	"dns":       `<g stroke="currentColor" stroke-width="1.5" fill="none" stroke-linecap="round" stroke-linejoin="round"><path d="M5 2.2 V13.8"/><path d="M5 3.6 H11.2 L13.2 5.5 L11.2 7.4 H5"/></g>`,
	"tls":       `<g stroke="currentColor" stroke-width="1.5" fill="none" stroke-linecap="round" stroke-linejoin="round"><rect x="3.4" y="7.2" width="9.2" height="6.6" rx="1.6"/><path d="M5.6 7.2 V5.2 a2.4 2.4 0 0 1 4.8 0 V7.2"/></g>`,
	"icmp":      `<g stroke="currentColor" stroke-width="1.5" fill="none" stroke-linecap="round"><path d="M3.2 8.6 a4.2 4.2 0 0 1 4.2 4.2"/><path d="M3.2 4.4 a8.4 8.4 0 0 1 8.4 8.4"/></g><circle cx="3.6" cy="12.4" r="1.4" fill="currentColor"/>`,
}

// KindIcon renders the 16px monoline glyph for a kind.
func KindIcon(kind string) HTML {
	path, ok := kinds[kind]
	if !ok {
		kind, path = "http", kinds["http"]
	}
	return HTML(`<span class="vk-kind" title="` + kind + `"><svg viewBox="0 0 16 16" role="img" aria-label="` + kind + `">` + path + `</svg></span>`)
}

// Option is a select or segmented choice.
type Option struct {
	Value string
	Label string
}

// Opts builds options from value, label pairs; a lone value is its own label.
func Opts(kv ...string) []Option {
	out := make([]Option, 0, (len(kv)+1)/2)
	for i := 0; i < len(kv); i += 2 {
		o := Option{Value: kv[i], Label: kv[i]}
		if i+1 < len(kv) {
			o.Label = kv[i+1]
		}
		out = append(out, o)
	}
	return out
}

func options(list []Option, value string) string {
	var b strings.Builder
	for _, o := range list {
		b.WriteString(`<option value="` + esc(o.Value) + `"`)
		if o.Value == value {
			b.WriteString(" selected")
		}
		b.WriteString(">" + esc(o.Label) + "</option>")
	}
	return b.String()
}

// FieldProps: label, control and one line of help.
type FieldProps struct {
	ID          string
	Name        string
	Label       string
	Value       string
	Placeholder string
	Hint        string
	Error       string
	Mono        bool
	// Control is input (default), select or textarea.
	Control string
	Options []Option
	Rows    int
	// Type is the input type: text (default), password, url, email, search.
	Type         string
	Prefix       string
	Suffix       string
	Disabled     bool
	Autocomplete string
	// Otp styles a six-digit one-time code: numeric keyboard, large spaced mono.
	Otp bool
	// HTML replaces the control; Before and After sit beside it. All trusted.
	HTML   HTML
	Before HTML
	After  HTML
	// Attrs are extra control attributes rendered as given (use Attr).
	Attrs string
}

// Field renders a form field.
func Field(p FieldProps) HTML {
	id := p.ID
	if id == "" {
		id = "f"
	}
	id = esc(id)
	hid := ""
	if p.ID != "" {
		hid = id + "-msg"
	}
	name := p.Name
	if name == "" {
		name = p.ID
	}
	if name == "" {
		name = "f"
	}
	attrs := ` id="` + id + `" name="` + esc(name) + `"`
	if (p.Error != "" || p.Hint != "") && hid != "" {
		attrs += ` aria-describedby="` + hid + `"`
	}
	if p.Error != "" {
		attrs += ` aria-invalid="true"`
	}
	if p.Disabled {
		attrs += " disabled"
	}
	cls := "vk-input"
	if p.Mono {
		cls += " vk-input--mono"
	}
	if p.Otp {
		cls += " vk-input--otp"
		attrs += ` inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code"`
	}
	var el string
	switch p.Control {
	case "select":
		el = `<span class="vk-select"><select class="` + cls + `"` + attrs + p.Attrs + `>` + options(p.Options, p.Value) + `</select></span>`
	case "textarea":
		rows := p.Rows
		if rows == 0 {
			rows = 3
		}
		first := "" // HTML drops one line break right after the tag
		if strings.HasPrefix(p.Value, "\n") || strings.HasPrefix(p.Value, "\r") {
			first = "\n"
		}
		el = `<textarea class="` + cls + ` vk-input--area"` + attrs + ` rows="` + strconv.Itoa(rows) + `" placeholder="` + esc(p.Placeholder) + `"` + p.Attrs + `>` + first + esc(p.Value) + `</textarea>`
	default:
		typ := p.Type
		if typ == "" {
			typ = "text"
		}
		el = `<input class="` + cls + `"` + attrs + ` type="` + esc(typ) + `" value="` + esc(p.Value) + `" placeholder="` + esc(p.Placeholder) + `"`
		if p.Autocomplete != "" && !p.Otp {
			el += ` autocomplete="` + esc(p.Autocomplete) + `"`
		}
		el += p.Attrs + ">"
		if p.Prefix != "" || p.Suffix != "" {
			wrapped := `<span class="vk-affix">`
			if p.Prefix != "" {
				wrapped += `<span class="vk-affix__text">` + esc(p.Prefix) + `</span>`
			}
			wrapped += el
			if p.Suffix != "" {
				wrapped += `<span class="vk-affix__text">` + esc(p.Suffix) + `</span>`
			}
			el = wrapped + "</span>"
		}
	}
	if p.HTML != "" {
		el = string(p.HTML)
	}
	if p.Before != "" || p.After != "" {
		el = `<div class="vk-field__row">` + string(p.Before) + el + string(p.After) + "</div>"
	}
	var b strings.Builder
	b.WriteString(`<div class="vk-field`)
	if p.Error != "" {
		b.WriteString(" vk-field--error")
	}
	b.WriteString(`">`)
	if p.HTML != "" {
		b.WriteString(`<span class="vk-field__label">` + esc(p.Label) + `</span>`)
	} else {
		b.WriteString(`<label class="vk-field__label" for="` + id + `">` + esc(p.Label) + `</label>`)
	}
	b.WriteString(el)
	idAttr := ""
	if hid != "" {
		idAttr = ` id="` + hid + `"`
	}
	switch {
	case p.Error != "":
		b.WriteString(`<span class="vk-field__error"` + idAttr + `>` + string(Glyph("down", "")) + esc(p.Error) + `</span>`)
	case p.Hint != "":
		b.WriteString(`<span class="vk-field__hint"` + idAttr + `>` + esc(p.Hint) + `</span>`)
	}
	b.WriteString("</div>")
	return HTML(b.String())
}

// FieldRow puts two to four rendered fields side by side.
func FieldRow(fields []HTML, lead bool) HTML {
	cls := "vk-fieldrow"
	switch {
	case lead:
		cls += " vk-fieldrow--lead"
	case len(fields) > 2:
		cls += " vk-fieldrow--" + strconv.Itoa(len(fields))
	}
	var b strings.Builder
	b.WriteString(`<div class="` + cls + `">`)
	for _, f := range fields {
		b.WriteString(string(f))
	}
	b.WriteString("</div>")
	return HTML(b.String())
}

// CheckboxProps: a native checkbox with label and optional hint.
type CheckboxProps struct {
	Label     string
	LabelHTML HTML
	Name      string
	ID        string
	Value     string
	Checked   bool
	Disabled  bool
	Hint      string
	Attrs     string
}

// Checkbox renders a checkbox.
func Checkbox(p CheckboxProps) HTML {
	name := p.Name
	if name == "" {
		name = p.ID
	}
	if name == "" {
		name = "c"
	}
	var b strings.Builder
	b.WriteString(`<label class="vk-check"><input type="checkbox" name="` + esc(name) + `"`)
	if p.Value != "" {
		b.WriteString(` value="` + esc(p.Value) + `"`)
	}
	if p.Checked {
		b.WriteString(" checked")
	}
	if p.Disabled {
		b.WriteString(" disabled")
	}
	b.WriteString(p.Attrs)
	b.WriteString(`><span class="vk-check__text">`)
	if p.LabelHTML != "" {
		b.WriteString(string(p.LabelHTML))
	} else {
		b.WriteString(esc(p.Label))
	}
	if p.Hint != "" {
		b.WriteString(`<span class="vk-check__hint">` + esc(p.Hint) + `</span>`)
	}
	b.WriteString("</span></label>")
	return HTML(b.String())
}

// Switch renders an immediate on/off control; attrs carry hx-post.
func Switch(checked bool, label string, attrs string) HTML {
	if label == "" {
		label = "Enabled"
	}
	word := "off"
	if checked {
		word = "on"
	}
	return HTML(`<button type="button" class="vk-switch" role="switch" aria-checked="` + strconv.FormatBool(checked) + `" aria-label="` + esc(label) + `"` + attrs + `>` +
		`<span class="vk-switch__track" aria-hidden="true"></span><span class="vk-switch__word">` + word + `</span></button>`)
}

// SegmentedProps: a radio or checkbox group drawn as one control.
type SegmentedProps struct {
	Name    string
	Label   string
	Options []Option
	Value   []string
	Multi   bool
	Mono    bool
	// Attrs are extra attributes on every input, for htmx triggers.
	Attrs string
}

// Segmented renders the group.
func Segmented(p SegmentedProps) HTML {
	typ, role := "radio", "radiogroup"
	if p.Multi {
		typ, role = "checkbox", "group"
	}
	name := p.Name
	if name == "" {
		name = "seg"
	}
	cls := "vk-seg"
	if p.Mono {
		cls += " vk-seg--mono"
	}
	var b strings.Builder
	b.WriteString(`<div class="` + cls + `" role="` + role + `" aria-label="` + esc(p.Label) + `">`)
	for _, o := range p.Options {
		b.WriteString(`<label class="vk-seg__opt"><input type="` + typ + `" name="` + esc(name) + `" value="` + esc(o.Value) + `"`)
		for _, v := range p.Value {
			if v == o.Value {
				b.WriteString(" checked")
				break
			}
		}
		b.WriteString(p.Attrs)
		b.WriteString(`><span>` + esc(o.Label) + `</span></label>`)
	}
	b.WriteString("</div>")
	return HTML(b.String())
}

// KindInfo lists the six kinds with their card texts.
var KindInfo = [][3]string{
	{"heartbeat", "Heartbeat", "jobs ping vink"}, {"http", "HTTP", "requests a URL"}, {"tcp", "TCP", "opens a port"},
	{"dns", "DNS", "resolves a name"}, {"tls", "TLS certificate", "checks expiry"}, {"icmp", "ICMP ping", "pings a host"},
}

// KindPicker renders the six kinds as radio cards; locked disables the
// others on edit. attrs go on every radio, for the htmx kind switch.
func KindPicker(value string, locked bool, attrs string) HTML {
	if value == "" {
		value = "heartbeat"
	}
	var b strings.Builder
	b.WriteString(`<fieldset class="vk-kinds"><legend class="vk-field__label">Kind</legend><div class="vk-kinds__grid">`)
	for _, k := range KindInfo {
		b.WriteString(`<label class="vk-kindopt"><input type="radio" name="kind" value="` + k[0] + `"`)
		if k[0] == value {
			b.WriteString(" checked")
		}
		if locked && k[0] != value {
			b.WriteString(" disabled")
		}
		b.WriteString(attrs)
		b.WriteString(`><span class="vk-kindopt__card">` + string(KindIcon(k[0])) + `<span class="vk-kindopt__name">` + k[1] + `</span><span class="vk-kindopt__desc">` + k[2] + `</span></span></label>`)
	}
	b.WriteString("</div></fieldset>")
	return HTML(b.String())
}

// Disclosure renders a details element with a mono summary.
func Disclosure(title, summary string, body HTML, open bool) HTML {
	if title == "" {
		title = "Advanced"
	}
	var b strings.Builder
	b.WriteString(`<details class="vk-details"`)
	if open {
		b.WriteString(" open")
	}
	b.WriteString(`><summary><span class="vk-details__title">` + esc(title) + `</span>`)
	if summary != "" {
		b.WriteString(`<span class="vk-details__sum">` + esc(summary) + `</span>`)
	}
	b.WriteString(`</summary><div class="vk-details__body">` + string(body) + `</div></details>`)
	return HTML(b.String())
}

var toneGlyph = map[string]string{"ok": "up", "error": "down", "warn": "late"}

// Notice renders an inline result: ok, error, warn or info.
func Notice(tone, title, text string, html HTML) HTML {
	if tone == "" {
		tone = "info"
	}
	role := "status"
	if tone == "error" {
		role = "alert"
	}
	var b strings.Builder
	b.WriteString(`<div class="vk-notice vk-notice--` + esc(tone) + `" role="` + role + `">`)
	if g, ok := toneGlyph[tone]; ok {
		b.WriteString(string(Glyph(g, "")))
	}
	b.WriteString(`<div class="vk-notice__text"><p>`)
	if title != "" {
		b.WriteString(`<b class="vk-notice__title">` + esc(title) + `</b> `)
	}
	b.WriteString(esc(text) + "</p>" + string(html) + "</div></div>")
	return HTML(b.String())
}

var yamlKeyRe = regexp.MustCompile(`^(\s*(?:- )?)([\w.-]+:)`)

// Code renders read-only code with an optional Copy; yaml dims the keys.
func Code(text string, copy bool, copyLabel string, yaml bool) HTML {
	body := esc(text)
	if yaml {
		lines := strings.Split(body, "\n")
		for i, l := range lines {
			lines[i] = yamlKeyRe.ReplaceAllString(l, "$1<i>$2</i>")
		}
		body = strings.Join(lines, "\n")
	}
	var b strings.Builder
	b.WriteString(`<div class="vk-codebox"><pre class="vk-code">` + body + `</pre>`)
	if copy {
		if copyLabel == "" {
			copyLabel = "Copy"
		}
		b.WriteString(`<button type="button" class="vk-btn vk-copy" data-copy="` + esc(text) + `">` + esc(copyLabel) + `</button>`)
	}
	b.WriteString("</div>")
	return HTML(b.String())
}

// Panel renders an inline add or edit form box.
func Panel(title, note string, body, actions HTML, id string) HTML {
	var b strings.Builder
	b.WriteString(`<section class="vk-panel"`)
	if id != "" {
		b.WriteString(` id="` + esc(id) + `"`)
	}
	b.WriteString(">")
	if title != "" {
		b.WriteString(`<div class="vk-panel__head"><h2>` + esc(title) + `</h2>`)
		if note != "" {
			b.WriteString("<p>" + esc(note) + "</p>")
		}
		b.WriteString("</div>")
	}
	b.WriteString(string(body))
	if actions != "" {
		b.WriteString(`<div class="vk-actions">` + string(actions) + `</div>`)
	}
	b.WriteString("</section>")
	return HTML(b.String())
}

// TopBarProps: the signed-in header. Menu and UserMenu are Menu()
// panels inside the two <details> popovers; Open draws one open.
type TopBarProps struct {
	Org       string
	Project   string
	Section   string // monitors (default), incidents, settings, none, org
	Incidents int
	Failing   int // channels whose alerts do not arrive
	User      string
	Hrefs     map[string]string // home, monitors, incidents, settings
	Menu      HTML
	UserMenu  HTML
	Open      string // switcher or user
	// SearchAttrs are extra attributes on the search input, for the app's
	// form binding; goldens leave them empty.
	SearchAttrs string
}

// names are the org and the project, escaped, or the kit's examples.
func (p TopBarProps) names() (org, proj string) {
	org, proj = p.Org, p.Project
	if org == "" {
		org = "w4j"
	}
	if proj == "" {
		proj = "homelab"
	}
	return esc(org), esc(proj)
}

func (p TopBarProps) href(id, def string) string {
	if v, ok := p.Hrefs[id]; ok && v != "" {
		return esc(v)
	}
	return def
}

// TopNav renders the header's section links with the incident badge, which
// a poll refreshes on its own.
func TopNav(p TopBarProps) HTML {
	org, proj := p.names()
	cur := p.Section
	if cur == "" {
		cur = "monitors"
	}
	base := "/o/" + org + "/p/" + proj
	link := func(id, label, def, extra string) string {
		s := `<a class="vk-top__link" href="` + p.href(id, def) + `"`
		if cur == id {
			s += ` aria-current="page"`
		}
		return s + ">" + label + extra + "</a>"
	}
	count := ""
	if p.Incidents > 0 {
		n := strconv.Itoa(p.Incidents)
		count = `<span class="vk-top__count" title="` + n + ` open">` + string(Glyph("down", "")) + n + `</span>`
	}
	failing := ""
	if p.Failing > 0 {
		n, are := strconv.Itoa(p.Failing), " channels are"
		if p.Failing == 1 {
			are = " channel is"
		}
		failing = `<span class="vk-top__count" title="` + n + are + ` failing">` + string(Glyph("down", "")) + n + `</span>`
	}
	return HTML(`<nav class="vk-top__nav" aria-label="Project">` + link("monitors", "Monitors", base, "") + link("incidents", "Incidents", base+"/incidents", count) + link("settings", "Settings", base+"/settings/channels", failing) + `</nav>`)
}

// TopBar renders the header.
func TopBar(p TopBarProps) HTML {
	org, proj := p.names()
	user := p.User
	if user == "" {
		user = "j"
	}
	initial := strings.ToUpper(string([]rune(user)[0]))
	openSwitcher, openUser := "", ""
	if p.Open == "switcher" {
		openSwitcher = " open"
	}
	if p.Open == "user" {
		openUser = " open"
	}
	return HTML(`<header class="vk-top"><a class="vk-top__mark" href="` + p.href("home", "/") + `">` + string(Mark(22)) + `<span>vink</span></a>` +
		`<details class="vk-popover vk-top__switch"` + openSwitcher + `>` +
		`<summary class="vk-top__crumb" title="Switch project">` + org + ` / <b>` + proj + `</b><i class="vk-caret" aria-hidden="true"></i></summary>` + string(p.Menu) + `</details>` +
		string(TopNav(p)) +
		`<input class="vk-input vk-top__search" type="search" placeholder="Search monitors  /" aria-label="Search monitors"` + p.SearchAttrs + `>` +
		`<details class="vk-popover vk-popover--end"` + openUser + `><summary class="vk-top__user" title="` + esc(user) + `">` + esc(initial) + `</summary>` + string(p.UserMenu) + `</details></header>`)
}

// MenuItem is one entry of a Menu group; Meta is trusted HTML.
type MenuItem struct {
	Label   string
	Href    string
	Current bool
	Meta    HTML
	Quiet   bool
}

// MenuAction is a small link at the right of a group's label row.
type MenuAction struct{ Label, Href string }

// MenuGroup is one hairline-separated block of a Menu. Actions need a
// Label: they sit on its row.
type MenuGroup struct {
	Label   string
	Role    string
	Actions []MenuAction
	Items   []MenuItem
}

// Menu renders the popover panel of the switcher and user menus.
func Menu(groups []MenuGroup) HTML { return MenuFiltered("", groups) }

// MenuFiltered is Menu with a field first that narrows the items as the
// viewer types; filter is its placeholder, and empty means no field.
func MenuFiltered(filter string, groups []MenuGroup) HTML {
	var b strings.Builder
	b.WriteString(`<div class="vk-menu">`)
	if filter != "" {
		b.WriteString(`<input class="vk-input vk-menu__filter" type="search" placeholder="` + esc(filter) + `" aria-label="` + esc(filter) + `" autocomplete="off">`)
	}
	for i, g := range groups {
		if i > 0 {
			b.WriteString(`<hr class="vk-menu__sep">`)
		}
		b.WriteString(`<div class="vk-menu__group">`)
		if g.Label != "" {
			b.WriteString(`<div class="vk-menu__label"><span>` + esc(g.Label) + `</span>`)
			if g.Role != "" {
				b.WriteString(string(Tag(g.Role)))
			}
			if len(g.Actions) > 0 {
				b.WriteString(`<span class="vk-menu__acts">`)
				for _, a := range g.Actions {
					href := a.Href
					if href == "" {
						href = "#"
					}
					b.WriteString(`<a class="vk-menu__act" href="` + esc(href) + `">` + esc(a.Label) + `</a>`)
				}
				b.WriteString(`</span>`)
			}
			b.WriteString("</div>")
		}
		for _, it := range g.Items {
			href := it.Href
			if href == "" {
				href = "#"
			}
			b.WriteString(`<a class="vk-menu__item`)
			if it.Quiet {
				b.WriteString(" vk-menu__item--quiet")
			}
			b.WriteString(`" href="` + esc(href) + `"`)
			if it.Current {
				b.WriteString(` aria-current="page"`)
			}
			b.WriteString(`><span>` + esc(it.Label) + `</span>`)
			if it.Meta != "" {
				b.WriteString(`<span class="vk-menu__meta">` + string(it.Meta) + `</span>`)
			}
			b.WriteString("</a>")
		}
		b.WriteString("</div>")
	}
	b.WriteString("</div>")
	return HTML(b.String())
}

// StateCountsProps are monitors per state.
type StateCountsProps struct {
	Down, Late, Up, Paused, New int
	// Problems shows only down and late, or "all up".
	Problems bool
}

// StateCounts renders counts per state with their glyphs.
func StateCounts(p StateCountsProps) HTML {
	type pair struct {
		state string
		n     int
	}
	all := []pair{{"down", p.Down}, {"late", p.Late}, {"up", p.Up}, {"paused", p.Paused}, {"new", p.New}}
	order := all
	if p.Problems {
		order = all[:2]
	}
	total := 0
	for _, x := range all {
		total += x.n
	}
	var b strings.Builder
	for _, x := range order {
		if x.n > 0 {
			n := strconv.Itoa(x.n)
			b.WriteString(`<span class="vk-counts__n vk-counts__n--` + x.state + `" title="` + n + ` ` + x.state + `">` + string(Glyph(x.state, "")) + n + `</span>`)
		}
	}
	if b.Len() == 0 {
		if total > 0 {
			b.WriteString(`<span class="vk-counts__n vk-counts__n--up">` + string(Glyph("up", "")) + `all up</span>`)
		} else {
			b.WriteString(`<span class="vk-counts__none">no monitors</span>`)
		}
	}
	return HTML(`<span class="vk-counts">` + b.String() + `</span>`)
}

// Avatar renders the initial in a 28px circle.
func Avatar(name string) HTML {
	if name == "" {
		name = "?"
	}
	return HTML(`<span class="vk-avatar" aria-hidden="true">` + esc(strings.ToUpper(string([]rune(name)[0]))) + `</span>`)
}

// InlineSelectProps: a select inside a list row that saves on change.
type InlineSelectProps struct {
	Label    string
	Name     string
	Options  []Option
	Value    string
	Disabled bool
	// Attrs are extra select attributes, for hx-post.
	Attrs string
}

// InlineSelect renders the row-level select.
func InlineSelect(p InlineSelectProps) HTML {
	name := p.Name
	if name == "" {
		name = "v"
	}
	s := `<span class="vk-select vk-select--inline"><select class="vk-input" name="` + esc(name) + `" aria-label="` + esc(p.Label) + `"`
	if p.Disabled {
		s += " disabled"
	}
	return HTML(s + p.Attrs + ">" + options(p.Options, p.Value) + "</select></span>")
}

// Usage renders quota use as a meter and words; max 0 means no quota.
func Usage(value, max int, label string) HTML {
	v := strconv.Itoa(value)
	what := esc(label)
	if max <= 0 {
		return HTML(`<span class="vk-usage"><span class="vk-usage__text">` + v + ` ` + what + ` · no quota</span></span>`)
	}
	m := strconv.Itoa(max)
	return HTML(`<span class="vk-usage"><meter class="vk-usage__meter" min="0" max="` + m + `" value="` + v + `" low="` + jsNumber(float64(max)*0.8) + `" high="` + jsNumber(float64(max)*0.95) + `" optimum="0" title="` + v + ` of ` + m + ` ` + what + `"></meter>` +
		`<span class="vk-usage__text">` + v + ` / ` + m + ` ` + what + `</span></span>`)
}

// jsNumber formats a float the way JavaScript's string conversion does:
// no trailing zeros, no exponent for these magnitudes.
func jsNumber(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// Tab is one settings tab.
type Tab struct {
	ID    string
	Label string
	Count *int
	Href  string
}

// Tabs renders page sections as links.
func Tabs(tabs []Tab, current, label string) HTML {
	if label == "" {
		label = "Sections"
	}
	var b strings.Builder
	b.WriteString(`<nav class="vk-tabs" aria-label="` + esc(label) + `">`)
	for _, t := range tabs {
		href := t.Href
		if href == "" {
			href = "#"
		}
		b.WriteString(`<a class="vk-tab" href="` + esc(href) + `"`)
		if t.ID == current {
			b.WriteString(` aria-current="page"`)
		}
		b.WriteString(">" + esc(t.Label))
		if t.Count != nil {
			b.WriteString(`<span class="vk-tab__n">` + strconv.Itoa(*t.Count) + `</span>`)
		}
		b.WriteString("</a>")
	}
	b.WriteString("</nav>")
	return HTML(b.String())
}

// IncidentRowProps: one incident.
type IncidentRowProps struct {
	ID        string // tells the rows apart when a poll morphs the list
	State     string // open (default), acked, resolved
	Name      string
	Slug      string
	Href      string
	Reason    string
	Opened    string
	OpenedAbs string
	Duration  string
	AckedBy   string
	AckedAt   string // when it was acked, the second line under AckedBy
	Resolved  string
	// AckHTML replaces the plain Ack button, for a form. Trusted.
	AckHTML HTML
	// Note is the line people wrote about the incident. NoteHref is the
	// link that opens its form, for those who may write it. NoteAction
	// set renders the form in place, with NoteCancel as the way out and
	// NoteExtra (trusted, the CSRF field) inside it.
	Note, NoteHref         string
	NoteAction, NoteCancel string
	NoteExtra              HTML
}

// IncidentRow renders one incident row.
func IncidentRow(p IncidentRowProps) HTML {
	s := p.State
	if s == "" {
		s = "open"
	}
	done := s == "resolved"
	var act string
	switch s {
	case "open":
		if p.AckHTML != "" {
			act = string(p.AckHTML)
		} else {
			act = string(Button(ButtonProps{Label: "Ack"}))
		}
	case "acked":
		by := p.AckedBy
		if by == "" {
			by = "j"
		}
		by = "acked by " + by
		act = `<span title="` + esc(by) + `">` + esc(by) + "</span>"
		if p.AckedAt != "" {
			act += "<span>" + esc(p.AckedAt) + "</span>"
		}
	default:
		act = "<span>resolved " + esc(p.Resolved) + "</span>"
		if p.NoteHref != "" && p.Note == "" && p.NoteAction == "" {
			act += `<a class="vk-link" href="` + esc(p.NoteHref) + `">add note</a>`
		}
	}
	note := ""
	switch {
	case p.NoteAction != "":
		cancel := p.NoteCancel
		if cancel == "" {
			cancel = "#"
		}
		note = `<form class="vk-irow__note vk-irow__note--form" method="post" action="` + esc(p.NoteAction) + `">` + string(p.NoteExtra) +
			`<input class="vk-input" type="text" name="note" value="` + esc(p.Note) + `" maxlength="280" aria-label="Note" placeholder="What is going on, in a sentence" autocomplete="off" autofocus>` +
			string(Button(ButtonProps{Label: "Save", Variant: "primary", Type: "submit"})) + string(Button(ButtonProps{Label: "Cancel", Href: cancel})) +
			`<span class="vk-field__hint">Shown on status pages that list incidents.</span></form>`
	case p.Note != "":
		note = `<div class="vk-irow__note"><span>` + esc(p.Note) + `</span>`
		if p.NoteHref != "" {
			note += `<a class="vk-link" href="` + esc(p.NoteHref) + `">Edit note</a>`
		}
		note += `</div>`
	case p.NoteHref != "" && s != "resolved":
		note = `<div class="vk-irow__note"><a class="vk-link" href="` + esc(p.NoteHref) + `">Add a note</a></div>`
	}
	href := p.Href
	if href == "" {
		href = "#"
	}
	g := "down"
	if done {
		g = "up"
	}
	live := ""
	if !done {
		live = " vk-irow__data--live"
	}
	id := ""
	if p.ID != "" {
		id = Attr("id", p.ID)
	}
	return HTML(`<div class="vk-irow vk-irow--` + esc(s) + `"` + id + `>` + string(Glyph(g, "")) +
		`<a class="vk-irow__name" href="` + esc(href) + `"><span>` + esc(p.Name) + `</span><span class="vk-row__slug">` + esc(p.Slug) + `</span></a>` +
		`<span class="vk-irow__data" title="` + esc(p.Reason) + `">` + esc(p.Reason) + `</span>` +
		`<span class="vk-irow__data" title="` + esc(p.OpenedAbs) + `">` + esc(p.Opened) + `</span>` +
		`<span class="vk-irow__data` + live + `">` + esc(p.Duration) + `</span>` +
		`<span class="vk-irow__act">` + act + `</span></div>` + note)
}

// Cell is one fixed-width cell of a settings row.
type Cell struct {
	Text string
	HTML HTML
	Size string // s, m (default), l
	Mono bool
	Ink  bool
}

// SettingsRowProps: one row of a settings list.
type SettingsRowProps struct {
	Title     string
	TitleHTML HTML
	Sub       string
	// Prose sets Sub as a sentence instead of mono data (owner actions).
	Prose   bool
	Lead    string
	HasLead bool
	Muted   bool
	// Href makes the title a link that opens the row's drawer; Current marks the open one.
	Href    string
	Current bool
	Cells   []Cell
	Actions HTML
}

// SettingsRow renders one settings list row.
func SettingsRow(p SettingsRowProps) HTML {
	var b strings.Builder
	b.WriteString(`<div class="vk-srow`)
	if p.Muted {
		b.WriteString(" vk-srow--muted")
	}
	b.WriteString(`"`)
	if p.Current {
		b.WriteString(` aria-current="true"`)
	}
	b.WriteString(">")
	if p.HasLead || p.Lead != "" {
		b.WriteString(`<span class="vk-srow__lead">` + p.Lead + `</span>`)
	}
	title := esc(p.Title)
	if p.TitleHTML != "" {
		title = string(p.TitleHTML)
	}
	if p.Href != "" {
		title = `<a class="vk-srow__link" href="` + esc(p.Href) + `">` + title + `</a>`
	}
	b.WriteString(`<div class="vk-srow__main"><span class="vk-srow__title">` + title + "</span>")
	if p.Sub != "" {
		cls := "vk-srow__sub"
		if p.Prose {
			cls += " vk-srow__sub--prose"
		}
		b.WriteString(`<span class="` + cls + `" title="` + esc(p.Sub) + `">` + esc(p.Sub) + `</span>`)
	}
	b.WriteString("</div>")
	for _, c := range p.Cells {
		size := c.Size
		if size == "" {
			size = "m"
		}
		b.WriteString(`<span class="vk-srow__cell vk-srow__cell--` + size)
		if c.Mono {
			b.WriteString(" vk-srow__cell--mono")
		}
		if c.Ink {
			b.WriteString(" vk-srow__cell--ink")
		}
		b.WriteString(`">`)
		if c.HTML != "" {
			b.WriteString(string(c.HTML))
		} else {
			b.WriteString(esc(c.Text))
		}
		b.WriteString("</span>")
	}
	b.WriteString(`<span class="vk-srow__actions">` + string(p.Actions) + `</span></div>`)
	return HTML(b.String())
}

// PingURL renders the ping URL with the slug highlighted and a Copy button.
// base ends with "/ping/".
func PingURL(base, key, slug string) HTML {
	if base == "" {
		base = "https://vink.example.com/ping/"
	}
	if key == "" {
		key = "k7f3q9x2mz"
	}
	if slug == "" {
		slug = "nightly-backup"
	}
	base, key, slug = esc(base), esc(key), esc(slug)
	url := base + key + "/" + slug
	return HTML(`<div class="vk-ping"><code class="vk-ping__url">` + base + key + `/<b>` + slug + `</b></code><button type="button" class="vk-btn vk-copy" data-copy="` + url + `">Copy</button></div>`)
}

func f1(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

// ChartPoint is one sample of a LatencyChart: X from 0 (the start of the
// window) to 1 (now), Ms the response time.
type ChartPoint struct {
	X  float64
	Ms float64
}

// LatencyChartProps: response time over a window as one line from zero.
type LatencyChartProps struct {
	Points []ChartPoint
	Label  string   // for screen readers; "response time" when empty
	Legend []string // three parts under the chart, or none
}

// LatencyChart renders the response-time line of a pull monitor.
func LatencyChart(p LatencyChartProps) HTML {
	const w, h = 960.0, 64.0
	mx := 0.0
	for _, q := range p.Points {
		mx = max(mx, q.Ms)
	}
	xs := make([]string, len(p.Points))
	xy := make([]string, len(p.Points))
	for i, q := range p.Points {
		rel := 0.0
		if mx > 0 {
			rel = q.Ms / mx
		}
		xs[i] = f1(q.X * w)
		xy[i] = xs[i] + "," + f1(h-2-rel*(h-6))
	}
	label := p.Label
	if label == "" {
		label = "response time"
	}
	var b strings.Builder
	b.WriteString(`<div><svg class="vk-chart" viewBox="0 0 960 64" preserveAspectRatio="none" role="img" aria-label="` + esc(label) + `">`)
	if n := len(xy); n > 0 {
		line := strings.Join(xy, " ")
		b.WriteString(`<polygon points="` + xs[0] + `,64 ` + line + ` ` + xs[n-1] + `,64" fill="currentColor" fill-opacity="0.1"/>`)
		b.WriteString(`<polyline points="` + line + `" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round" stroke-linecap="round" vector-effect="non-scaling-stroke"/>`)
	}
	b.WriteString(`</svg>`)
	if len(p.Legend) == 3 {
		b.WriteString(`<div class="vk-uptime__legend"><span>` + esc(p.Legend[0]) + `</span><span>` + esc(p.Legend[1]) + `</span><span>` + esc(p.Legend[2]) + `</span></div>`)
	}
	b.WriteString(`</div>`)
	return HTML(b.String())
}

// Sparkline renders a 96x20 latency trend with the last point marked.
func Sparkline(points []float64, state string) HTML {
	const w, h = 96.0, 20.0
	n := len(points)
	if n == 0 {
		return HTML(`<svg class="vk-spark" viewBox="0 0 96 20" aria-hidden="true"></svg>`)
	}
	mn, mx := points[0], points[0]
	for _, v := range points {
		mn, mx = min(mn, v), max(mx, v)
	}
	span := mx - mn
	if span == 0 {
		span = 1
	}
	xy := make([]string, n)
	for i, v := range points {
		x := w
		if n > 1 {
			x = float64(i) * w / float64(n-1)
		}
		xy[i] = f1(x) + "," + f1(h-2-(v-mn)/span*(h-4))
	}
	cls := "vk-spark"
	if state != "" && state != "up" {
		cls += " vk-spark--" + st(state)
	}
	last := strings.SplitN(xy[n-1], ",", 2)
	return HTML(`<svg class="` + cls + `" viewBox="0 0 96 20" preserveAspectRatio="none" aria-hidden="true"><polyline points="` + strings.Join(xy, " ") +
		`" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round" stroke-linecap="round" vector-effect="non-scaling-stroke"/><circle cx="` + last[0] + `" cy="` + last[1] + `" r="2" fill="currentColor"/></svg>`)
}

// MonitorRowProps: one monitor in the list.
type MonitorRowProps struct {
	State   string
	Name    string
	Slug    string
	Kind    string
	Last    string
	LastAbs string
	Next    string
	Points  []float64 // nil for heartbeats
	Tags    []string
	Href    string
	Current bool
	// Attrs are extra anchor attributes, for htmx.
	Attrs string
	// Pick renders the row for select mode: a label around a checkbox
	// named slug, and no link.
	Pick bool
}

// MonitorRow renders one list row.
func MonitorRow(p MonitorRowProps) HTML {
	s := st(p.State)
	href := p.Href
	if href == "" {
		href = "#"
	}
	var b strings.Builder
	if p.Pick {
		b.WriteString(`<label class="vk-pick"><input class="vk-pick__box" type="checkbox" name="slug" value="` + esc(p.Slug) + `" aria-label="Select ` + esc(p.Name) + `, ` + s + `"><span class="vk-row">`)
	} else {
		b.WriteString(`<a class="vk-row" href="` + esc(href) + `"`)
		if p.Current {
			b.WriteString(` aria-current="true"`)
		}
		b.WriteString(p.Attrs)
		b.WriteString(">")
	}
	b.WriteString(string(Glyph(s, "vk-row__glyph")))
	b.WriteString(`<span class="vk-row__name"><span>` + esc(p.Name) + `</span><span class="vk-row__slug">` + esc(p.Slug) + `</span><span class="vk-sr">` + s + `</span></span>`)
	b.WriteString(string(KindIcon(p.Kind)))
	lastCls := ""
	if s == "down" || s == "late" {
		lastCls = " vk-row__data--" + s
	}
	b.WriteString(`<span class="vk-row__data` + lastCls + `" title="` + esc(p.LastAbs) + `">` + esc(p.Last) + `</span>`)
	if p.Points != nil {
		b.WriteString(string(Sparkline(p.Points, s)))
	} else {
		title := ""
		if p.Next != "" {
			title = Attr("title", p.Next)
		}
		b.WriteString(`<span class="vk-row__data"` + title + `>` + esc(p.Next) + `</span>`)
	}
	b.WriteString(`<span class="vk-row__tags"`)
	if len(p.Tags) > 0 {
		b.WriteString(` title="` + esc(strings.Join(p.Tags, " ")) + `"`)
	}
	b.WriteString(">")
	for _, t := range p.Tags {
		b.WriteString(string(Tag(t)))
	}
	if p.Pick {
		b.WriteString("</span></span></label>")
	} else {
		b.WriteString("</span></a>")
	}
	return HTML(b.String())
}

// BulkBar renders the actions over the monitor list in select mode.
func BulkBar() HTML {
	act := func(v, label string) string {
		return `<button type="submit" class="vk-btn" name="action" value="` + v + `">` + label + `</button>`
	}
	return HTML(`<div class="vk-bulk"><label class="vk-check"><input type="checkbox" data-pick-all><span>All</span></label>` + act("pause", "Pause") + act("resume", "Resume") +
		`<input class="vk-input vk-bulk__tag" type="text" name="tag" placeholder="tag" aria-label="Tag" autocomplete="off">` + act("tag-add", "Add tag") + act("tag-remove", "Remove tag") + `</div>`)
}

// UptimeBarProps is one uptime bar: a cell per period, oldest first.
type UptimeBarProps struct {
	Cells   []string // up, late, down or none
	Titles  []string // optional hover line per cell
	Compact bool     // 16px high, for the drawer
	Track   bool     // the 90-day look: one thin line, problem days stand up as marks
	Label   string   // for screen readers; "<n> days" when empty
	Legend  []string // three parts under the bar, or none
}

// UptimeBar renders one cell per period: up, late, down or none.
func UptimeBar(p UptimeBarProps) HTML {
	var b strings.Builder
	b.WriteString(`<div><div class="vk-uptime`)
	if p.Compact {
		b.WriteString(" vk-uptime--compact")
	}
	if p.Track {
		b.WriteString(" vk-uptime--track")
	}
	label := p.Label
	if label == "" {
		label = strconv.Itoa(len(p.Cells)) + " days"
	}
	b.WriteString(`" role="img" aria-label="` + esc(label) + `">`)
	for i, c := range p.Cells {
		b.WriteString(`<span class="vk-uptime__cell`)
		if c != "up" {
			b.WriteString(" vk-uptime__cell--" + esc(c))
		}
		b.WriteString(`"`)
		if i < len(p.Titles) && p.Titles[i] != "" {
			b.WriteString(` title="` + esc(p.Titles[i]) + `"`)
		}
		b.WriteString(`></span>`)
	}
	b.WriteString("</div>")
	if len(p.Legend) == 3 {
		b.WriteString(`<div class="vk-uptime__legend"><span>` + esc(p.Legend[0]) + `</span><span>` + esc(p.Legend[1]) + `</span><span>` + esc(p.Legend[2]) + `</span></div>`)
	}
	b.WriteString("</div>")
	return HTML(b.String())
}

// StatusBanner renders the status page headline.
func StatusBanner(state, text, detail string) HTML {
	if state == "" {
		state = "up"
	}
	g := state
	if state == "maintenance" {
		g = "paused"
	}
	var b strings.Builder
	b.WriteString(`<div class="vk-banner vk-banner--` + esc(state) + `" role="status">` + string(Glyph(g, "")) + `<span>` + esc(text) + `</span>`)
	if detail != "" {
		b.WriteString(`<span class="vk-banner__detail">` + esc(detail) + `</span>`)
	}
	b.WriteString("</div>")
	return HTML(b.String())
}

// EmptyState renders the first-run panel with the ping URL in a crontab line.
func EmptyState(base, key string) HTML {
	if base == "" {
		base = "https://vink.example.com/ping/"
	}
	if key == "" {
		key = "k7f3q9x2mz"
	}
	url := esc(base) + esc(key)
	return HTML(`<div class="vk-empty"><h3>No monitors yet</h3><p>Point a cron job at your project’s ping URL. The first ping creates the monitor.</p>` +
		`<pre class="vk-code"><i># every night at 03:00, then tell vink it ran</i>` + "\n" + `0 3 * * * restic backup &amp;&amp; curl -fsS <b>` + url + `/nightly-backup?create=1</b></pre>` +
		`<p>Or run <span class="vk-mono">vink apply -f vink.yaml</span> to declare them all at once.</p></div>`)
}

const markPaths = `<g stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" fill="none"><path d="M8 3.2 H6 a2.2 2.2 0 0 0 -2.2 2.2 V18.6 a2.2 2.2 0 0 0 2.2 2.2 H8"/><path d="M16 3.2 H18 a2.2 2.2 0 0 1 2.2 2.2 V18.6 a2.2 2.2 0 0 1 -2.2 2.2 H16"/></g>` +
	`<path d="M7.5 10.1 L10.5 12.9 L16.5 7.1" stroke="currentColor" stroke-width="2.9" stroke-linecap="round" stroke-linejoin="round" fill="none"/><rect x="9.6" y="16.2" width="4.8" height="2.2" rx="1.1" fill="currentColor"/>`

// Mark renders the vink mark as inline SVG in currentColor.
func Mark(size int) HTML {
	if size <= 0 {
		size = 24
	}
	s := strconv.Itoa(size)
	return HTML(`<svg viewBox="0 0 24 24" width="` + s + `" height="` + s + `" aria-hidden="true">` + markPaths + `</svg>`)
}

// DiffLine is one line of a stored-spec change: Op is " ", "-" or "+".
type DiffLine struct {
	Op   string
	Text string
}

// Diff renders a change as YAML lines: context muted, the old line marked
// "-", the new line marked "+". Never state colours.
func Diff(lines []DiffLine) HTML {
	var b strings.Builder
	b.WriteString(`<pre class="vk-diff">`)
	for _, l := range lines {
		cls := "vk-diff__line"
		switch l.Op {
		case "-":
			cls += " vk-diff__line--del"
		case "+":
			cls += " vk-diff__line--add"
		}
		op := l.Op
		if op == " " {
			op = ""
		}
		b.WriteString(`<span class="` + cls + `"><i aria-hidden="true">` + esc(op) + `</i>` + esc(l.Text) + `</span>`)
	}
	b.WriteString("</pre>")
	return HTML(b.String())
}

// AuditRowProps: one audit log entry.
type AuditRowProps struct {
	Time    string
	TimeAbs string
	Actor   string
	// ActorKind is user, key or system; State picks the glyph for system.
	ActorKind string
	State     string
	// Text is trusted HTML with the target in <code>.
	Text  HTML
	Scope string
	Via   string
	Diff  []DiffLine
	Meta  [][2]string
	Open  bool
}

// AuditRow renders one audit log entry; rows with a diff or meta are a
// <details> that opens in place.
func AuditRow(p AuditRowProps) HTML {
	sys := p.ActorKind == "system"
	var who string
	if sys {
		state := p.State
		if state == "" {
			state = "new"
		}
		who = string(Glyph(state, "vk-audit__glyph")) + "<span>vink</span>"
	} else {
		who = string(Avatar(p.Actor)) + "<span>" + esc(p.Actor)
		if p.ActorKind == "key" {
			who += ` <span class="vk-audit__key">api key</span>`
		}
		who += "</span>"
	}
	scope := ""
	if p.Scope != "" {
		scope = string(Tag(p.Scope))
	}
	sum := `<span class="vk-audit__time" title="` + esc(p.TimeAbs) + `">` + esc(p.Time) + `</span><span class="vk-audit__who">` + who + `</span>` +
		`<span class="vk-audit__what">` + string(p.Text) + `</span><span class="vk-audit__scope">` + scope + `</span><span class="vk-audit__via">` + esc(p.Via) + `</span>`
	body := ""
	if p.Diff != nil {
		body += string(Diff(p.Diff))
	}
	if p.Meta != nil {
		body += `<dl class="vk-kv">`
		for _, m := range p.Meta {
			body += "<dt>" + esc(m[0]) + "</dt><dd>" + esc(m[1]) + "</dd>"
		}
		body += "</dl>"
	}
	cls := "vk-audit"
	if sys {
		cls += " vk-audit--system"
	}
	if body == "" {
		flat := "vk-audit vk-audit--flat"
		if sys {
			flat += " vk-audit--system"
		}
		return HTML(`<div class="` + flat + `"><div class="vk-audit__sum">` + sum + `</div></div>`)
	}
	open := ""
	if p.Open {
		open = " open"
	}
	return HTML(`<details class="` + cls + `"` + open + `><summary class="vk-audit__sum">` + sum + `</summary><div class="vk-audit__body">` + body + `</div></details>`)
}

// Qr renders a QR code the server made as SVG, framed black on white in
// both themes so a phone reads it. svg is trusted.
func Qr(svg HTML, label, caption string) HTML {
	if label == "" {
		label = "QR code"
	}
	out := `<figure class="vk-qr"><div class="vk-qr__code" role="img" aria-label="` + esc(label) + `">` + string(svg) + `</div>`
	if caption != "" {
		out += "<figcaption>" + esc(caption) + "</figcaption>"
	}
	return HTML(out + "</figure>")
}

// RecoveryCodes renders ten one-time codes with Copy, shown once.
func RecoveryCodes(codes []string) HTML {
	var b strings.Builder
	b.WriteString(`<div class="vk-codes"><ol class="vk-codes__list">`)
	for _, c := range codes {
		b.WriteString("<li>" + esc(c) + "</li>")
	}
	b.WriteString(`</ol><button type="button" class="vk-btn vk-copy" data-copy="` + esc(strings.Join(codes, "\n")) + `">Copy codes</button></div>`)
	return HTML(b.String())
}

// Divider is a hairline with a few words in the middle, for the sign-in card.
func Divider(label string) HTML {
	if label == "" {
		label = "or"
	}
	return HTML(`<div class="vk-or" role="separator"><span>` + esc(label) + `</span></div>`)
}
