#!/usr/bin/env python3
"""Draw the diagrams of docs/design.md: docs/diagrams/*.png.

    python3 docs/diagrams/render.py            # all five
    python3 docs/diagrams/render.py page-map   # one

Needs Playwright for Python with Chromium (pip install playwright && playwright install chromium).
Each diagram is an SVG built below from boxes and arrows, coloured with the light theme of
docs/design-system/tokens.css, and shot at 2x. Keep every label true of the code and of
design.md: edit the function, re-run, commit the PNG with it.
"""
import html
import pathlib
import sys

from playwright.sync_api import sync_playwright

HERE = pathlib.Path(__file__).resolve().parent
TOKENS = (HERE.parent / "design-system" / "tokens.css").as_uri()
WIDTH = 1320


class Diagram:
    def __init__(self, title: str, height: int):
        self.height, self.parts = height, []
        self.text(40, 46, title, "title", "start")

    def text(self, x, y, s, cls="sub", anchor="middle"):
        self.parts.append(f'<text x="{x}" y="{y}" class="{cls}" text-anchor="{anchor}">{html.escape(s)}</text>')

    def box(self, x, y, w, h, title, *lines, kind="", mono=False):
        """A box with its title and lines centred; kind is core, sunk, up, late or down."""
        self.parts.append(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="10" class="box {kind}"/>')
        top = y + h / 2 - (len(lines) * 21) / 2 + 6
        self.text(x + w / 2, top, title, "name mono" if mono else "name")
        for i, line in enumerate(lines):
            self.text(x + w / 2, top + 22 + i * 21, line)

    def frame(self, x, y, w, h, title):
        self.parts.append(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="10" class="box sunk"/>')
        self.text(x + 24, y + 32, title, "name", "start")

    def diamond(self, cx, cy, w, h, *lines):
        self.parts.append(f'<path d="M{cx - w / 2} {cy}L{cx} {cy - h / 2}L{cx + w / 2} {cy}L{cx} {cy + h / 2}Z" class="box"/>')
        for i, line in enumerate(lines):
            self.text(cx, cy + 5 + (i - (len(lines) - 1) / 2) * 20, line, "plain")

    def line(self, *points, arrow=True, dashed=False):
        d = "M" + "L".join(f"{x} {y}" for x, y in points)
        self.parts.append(f'<path d="{d}" class="line{" dashed" if dashed else ""}"{" marker-end=" + chr(34) + "url(#a)" + chr(34) if arrow else ""}/>')

    def bus(self, x0, y0, y, y1, xs):
        """One line down from (x0, y0) that spreads at y and drops an arrow to y1 at each of xs."""
        self.line((x0, y0), (x0, y), arrow=False)
        self.line((min(xs + [x0]), y), (max(xs + [x0]), y), arrow=False)
        for x in xs:
            self.line((x, y), (x, y1))

    def html(self):
        return f"""<!doctype html><html data-theme="light"><meta charset="utf-8"><link rel="stylesheet" href="{TOKENS}"><style>
body {{ margin: 0; background: var(--ground); }} svg {{ display: block; }}
text {{ font: 400 15px var(--font-sans); fill: var(--ink-muted); }}
.title {{ font: 600 22px var(--font-sans); fill: var(--ink); }}
.name {{ font: 600 16px var(--font-sans); fill: var(--ink); }} .name.mono {{ font: 700 14.5px var(--font-mono); }}
.plain {{ fill: var(--ink); }} .cap {{ font: 700 12px var(--font-mono); letter-spacing: .08em; fill: var(--ink-faint); }}
.box {{ fill: var(--surface); stroke: var(--line-strong); stroke-width: 1.25; }}
.core {{ fill: var(--accent-soft); stroke: var(--accent); stroke-width: 2; }} .sunk {{ fill: var(--surface-sunk); stroke: var(--line); }}
.up {{ fill: var(--up-soft); stroke: var(--up); stroke-width: 2; }} .late {{ fill: var(--late-soft); stroke: var(--late); stroke-width: 2; }}
.down {{ fill: var(--down-soft); stroke: var(--down); stroke-width: 2; }}
.line {{ fill: none; stroke: var(--line-strong); stroke-width: 1.5; }} .dashed {{ stroke-dasharray: 5 5; }} marker path {{ fill: var(--line-strong); }}
</style><svg width="{WIDTH}" height="{self.height}" xmlns="http://www.w3.org/2000/svg">
<defs><marker id="a" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="8" markerHeight="8" orient="auto-start-reverse"><path d="M0 0L10 5L0 10Z"/></marker></defs>
{"".join(self.parts)}</svg></html>"""


def architecture():
    d = Diagram("Four transports, one service layer, one engine, one store", 640)
    for i, (t, s) in enumerate((("Web UI (htmx)", "html/template"), ("REST API", "JSON + YAML"), ("Ping ingress", "/ping/<key>/…"), ("Agent gateway", "WebSocket + token"))):
        x = 40 + i * 242
        d.box(x, 88, 222, 90, t, s)
        d.line((x + 111, 178), (x + 111, 230))
    d.box(40, 232, 948, 94, "Service layer (internal/service)", "scope and roles, validation, transactions, audit rows, change events", kind="core")
    d.line((514, 326), (514, 382))
    d.text(530, 360, "monitor changed", anchor="start")
    d.frame(40, 384, 948, 196, "Engine (internal/engine, goroutines)")
    for i, (t, a, b) in enumerate((("Scheduler", "deadlines, intervals,", "repeats"), ("Checker pool", "HTTP, TCP, DNS,", "TLS, ICMP"), ("State machine", "observations", "become states"), ("Dispatcher", "outbox: send,", "retry, give up"))):
        d.box(64 + i * 228, 436, 214, 116, t, a, b)
    d.box(1064, 232, 216, 348, "Store", "sqlc queries", "SQLite, WAL", "one writer,", "a pool of readers", "Postgres later")
    d.line((988, 279), (1062, 279))
    d.line((988, 482), (1062, 482))
    return d


def data_model():
    d = Diagram("Everything hangs off a project; a project hangs off an org", 860)
    w, h, gap = 194, 86, 15.2
    X = [40 + i * (w + gap) for i in range(6)]
    mid = [x + w / 2 for x in X]
    Y = [84, 232, 380, 528, 676]

    def b(c, r, t, s, kind=""):
        d.box(X[c], Y[r], w, h, t, s, kind=kind, mono=True)

    b(0, 0, "users", "subject, email, source")
    b(1, 0, "memberships", "user × org → role")
    b(2, 0, "orgs", "tenant, quotas", "core")
    d.line((X[0] + w, Y[0] + 43), (X[1] - 1, Y[0] + 43))
    d.line((X[2], Y[0] + 43), (X[1] + w + 1, Y[0] + 43))
    b(0, 1, "sessions", "and codes, resets")
    d.line((mid[0], Y[0] + h), (mid[0], Y[1] - 1))
    b(1, 1, "project_memberships", "user × project → role")
    d.line((X[0] + w - 24, Y[0] + h), (X[0] + w - 24, Y[1] - 32), (mid[1], Y[1] - 32), (mid[1], Y[1] - 1))
    b(2, 1, "projects", "slug, ping_key", "core")
    d.line((X[2], Y[1] + 43), (X[1] + w + 1, Y[1] + 43))
    d.bus(mid[2], Y[0] + h, Y[1] - 32, Y[1] - 1, [mid[2], mid[3], mid[4], mid[5]])
    b(3, 1, "org_routes", "projects, tags → channels")
    b(4, 1, "agents", "labels, token")
    b(5, 1, "invites", "org or one project")
    d.bus(mid[2], Y[1] + h, Y[2] - 31, Y[2] - 1, mid)
    for c, t, s in ((0, "api_keys *", "hash, ro | rw"), (1, "channels *", "kind, config"), (2, "routes", "tags → channels"), (3, "maintenance", "window, tags"), (4, "status_pages *", "slug, tags")):
        b(c, 2, t, s)
    b(5, 2, "monitors", "kind, spec, state", "core")
    b(1, 3, "deliveries", "event × channel")
    d.line((mid[1], Y[2] + h), (mid[1], Y[3] - 1))
    d.bus(mid[5], Y[2] + h, Y[3] - 31, Y[3] - 1, [mid[3], mid[4], mid[5]])
    b(3, 3, "observations", "ping or check")
    b(4, 3, "events", "state flips")
    b(5, 3, "incidents", "ack, note, resolved")
    b(3, 4, "bodies", "ping payloads")
    d.line((mid[3], Y[3] + h), (mid[3], Y[4] - 1))
    b(0, 4, "audit", "who changed what")
    b(1, 4, "admin_keys", "instance admin keys")
    d.text(40, Y[4] - 16, "BESIDE THE TREE", "cap", "start")
    d.text(40, 816, "* of a project, or of the org itself when it has no project", anchor="start")
    return d


def state_machine():
    d = Diagram("Late is the grace state between up and down; paused is sticky", 600)
    d.box(40, 208, 220, 84, "new", "also to late and down")
    d.box(376, 208, 220, 84, "up", kind="up")
    d.box(718, 208, 220, 84, "late", kind="late")
    d.box(1060, 208, 220, 84, "down", kind="down")
    d.line((260, 250), (374, 250))
    d.text(317, 238, "first ok")
    d.line((596, 234), (716, 234))
    d.text(657, 190, "deadline + tolerance passed · check failed")
    d.line((718, 268), (598, 268))
    d.text(657, 290, "ok")
    d.line((938, 250), (1058, 250))
    d.text(1000, 190, "grace over · threshold hit")
    d.line((486, 208), (486, 120), (1170, 120), (1170, 206))
    d.text(828, 108, "fail signal · exit ≠ 0 · run timeout (after failure_threshold)")
    d.line((1130, 292), (1130, 346), (540, 346), (540, 294))
    d.text(690, 370, "ok × recovery_threshold")
    d.box(376, 452, 220, 84, "paused")
    d.line((828, 292), (828, 418), arrow=False, dashed=True)
    d.line((1210, 292), (1210, 494), (598, 494), dashed=True)
    d.line((828, 418), (828, 494), arrow=False, dashed=True)
    d.line((430, 292), (430, 450), dashed=True)
    d.text(1000, 518, "pause, from any state")
    d.line((376, 494), (150, 494), (150, 294))
    d.text(262, 518, "resume, with a fresh deadline")
    return d


def page_map():
    d = Diagram("One list and one drawer per project; everything else is a tab", 700)
    w, gap = 164, 15.3
    X = [40 + i * (w + gap) for i in range(7)]
    mid = [x + w / 2 for x in X]
    for a, z, t, s in ((0, 2, "Section links and search", "in the project you are in"), (3, 4, "Org / project switcher", "projects with their states"), (5, 6, "User menu", "you")):
        d.box(X[a], 88, X[z] + w - X[a], 80, t, s, kind="sunk")
        d.bus((X[a] + X[z] + w) / 2, 168, 192, 215, mid[a:z + 1])
    boxes = (("Monitors", "home: one list,", "filter by state,", "tag, kind, text;", "select for bulk"), ("Incidents", "open first, ack", "and note inline,", "resolved below", ""), ("Settings", "channels, routes,", "maintenance,", "status pages,", "keys"), ("Projects", "every project you", "can open, by org", "", ""),
             ("Org settings", "members, projects,", "channels, routes,", "status pages,", "agents, audit log"), ("Account", "profile, password,", "two-factor,", "sessions", ""), ("Instance admin", "orgs, users,", "API keys, server,", "audit log", ""))
    for x, (t, *lines) in zip(X, boxes):
        d.box(x, 217, w, 136, t, *[s for s in lines if s], kind="core" if t == "Monitors" else "")
    d.line((mid[0], 353), (mid[0], 395))
    d.box(X[0], 397, w * 2 + gap, 110, "Monitor drawer", "state, ping URL, last 24 h, observations,", "events, YAML; create and edit form", "opens beside the list at its own URL")
    d.line((mid[0], 507), (mid[0], 549))
    d.box(X[0], 551, w * 2 + gap, 84, "Monitor history", "chart, 90 days, the whole timeline by day")
    d.text(X[3], 424, "WITHOUT THE TOP BAR", "cap", "start")
    d.box(X[3], 440, w * 2 + gap, 108, "Status page", "public or with a password,", "/s/<slug> or its own domain,", "of a project or an org")
    d.box(X[5], 440, w * 2 + gap, 108, "Sign-in pages", "/login and its code step,", "/invite/<token>,", "/reset/<token>")
    return d


def auth_flow():
    d = Diagram("Three credentials, one Scope: proxy identity, API key or session", 800)
    d.box(140, 80, 180, 46, "Request")
    rows = ((200, ("identity header from a", "trusted proxy + secret?"), "Proxy user", ("created on first sight; roles from", "groups, or set in vink")),
            (376, ("Bearer API key?",), "API key", ("vk_ one project or one org, vka_ the", "instance; ro or rw")),
            (552, ("session cookie?",), "Signed-in user", ("local account or OIDC;", "roles from the database")))
    prev = 126
    for i, (y, q, t, s) in enumerate(rows):
        d.line((230, prev), (230, y - 59))
        if i:
            d.text(244, y - 82, "no", anchor="start")
        d.diamond(230, y, 360, 114, *q)
        d.line((410, y), (558, y))
        d.text(440, y - 12, "yes")
        d.box(560, y - 52, 356, 104, t, *s)
        prev = y + 57
    d.text(738, 136, "UI routes only; never read on /api, /ping, /s, /metrics")
    d.line((230, prev), (230, 687))
    d.text(244, 660, "no", anchor="start")
    d.box(40, 689, 380, 76, "No credential", "401 on /api · /login or 403 on the UI")
    d.line((916, 200), (978, 200), (978, 552), (916, 552), arrow=False)
    d.line((916, 376), (1022, 376))
    d.box(1024, 312, 256, 128, "Scope in ctx", "org, project, user, and the", "higher of the roles in", "the org and in the project", kind="core")
    return d


DIAGRAMS = {"architecture": architecture, "data-model": data_model, "state-machine": state_machine, "page-map": page_map, "auth-flow": auth_flow}


def main() -> None:
    names = sys.argv[1:] or list(DIAGRAMS)
    with sync_playwright() as p:
        browser = p.chromium.launch()
        tmp = HERE / ".render.html"  # a file, so that tokens.css and its fonts load
        try:
            for name in names:
                d = DIAGRAMS[name]()
                tmp.write_text(d.html())
                page = browser.new_page(viewport={"width": WIDTH, "height": d.height}, device_scale_factor=2)
                page.goto(tmp.as_uri())
                page.evaluate("document.fonts.ready")
                wide = page.evaluate("""() => { const boxes = [...document.querySelectorAll('rect')].map(r => r.getBBox());
                    return [...document.querySelectorAll('text')].filter(t => { const b = t.getBBox(), cy = b.y + b.height / 2, cx = b.x + b.width / 2;
                        const inside = boxes.filter(r => cx > r.x && cx < r.x + r.width && cy > r.y && cy < r.y + r.height).sort((a, c) => a.width - c.width)[0];
                        return inside && b.width > inside.width - 12; }).map(t => t.textContent); }""")
                if wide:
                    raise SystemExit(f"{name}: does not fit its box: {wide}")
                page.screenshot(path=str(HERE / f"{name}.png"))
                page.close()
                print(f"{name}.png")
        finally:
            tmp.unlink(missing_ok=True)
        browser.close()


if __name__ == "__main__":
    main()
