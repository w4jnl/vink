# Changelog

User-facing changes per release, newest first. `scripts/release.sh` refuses to tag a version
that has no section here and uses the section as the GitHub release notes, so every release
updates this file first. Dates are the tag dates.

## 0.7.0 (2026-12-26)

- **Access to one project.** Besides a role in the whole org, a person can have a role in a single
  project: viewer, member or admin. They see that project and nothing else of the org. Where they
  have both, the higher role counts. Org admins give it on the Members tab under Project access,
  with an invite into one project, or with `vink admin user grant <user> --org <org> --project
  <project> --role <role>`. Roles in orgs work as before.
- **Groups for one project.** A proxy or OIDC group named `vink:<org>/<project>:<role>` gives a role
  in that project. The old default `group_pattern` in a config counts as the new default; a pattern
  of your own needs an optional `project` group for this.
- **API:** `PUT` and `DELETE /api/v1/admin/users/{user}/orgs/{org}/projects/{project}`; users and
  `/me` list `project_roles`.

## 0.6.0 (2026-12-26)

- **Failed alerts are visible.** A channel that does not deliver says so on the Channels tab, with
  the last error, and the Settings link counts such channels. An alert that waits for another try
  shows too, and a list names the alerts given up in the last 7 days. A passed test clears the
  warning. Org channels show the same in the org settings, and channels in the API have a
  `delivery` field.
- **Security: errors of a channel no longer contain its secrets.** The address of a Slack-style
  webhook is its secret, and it ended up in the log and the database when the target was away.
  The upgrade cleans the stored errors; replace the webhook if others can read old logs.
- Alerts still queued for a channel you switch off are dropped instead of retried for hours.

## 0.5.0 (2026-12-25)

- **`vink uptime --watch`** keeps the status view on screen and refreshes it every 30 seconds
  (`--interval` changes that) until you press Ctrl-C. It redraws in place and follows the
  terminal's width; a refresh that fails keeps the last view and says why. This is a CLI-only
  change: it works against a 0.4.0 server.
- `vink uptime --past` is now `--past-incidents`, which says what it counts; `--past-incidents 0`
  leaves past incidents out. The old name still works and prints a notice.
- **Security.** Built with Go 1.27.5, which fixes two vulnerabilities in `net/http`, and go-jose
  4.1.9, which fixes three in the parsing of OpenID Connect keys and tokens.
- **Security: replace a copied `secret.key`.** The repository carried a development `secret.key`
  up to 0.4.0. If your instance uses that file, for example because you ran `vink serve` in a
  clone, treat it as public: make a new key and enter channel secrets and two-factor again.
- **Security: sign-in and requests.** Sign-in codes sent in parallel no longer get past the limit
  of five. Behind a proxy sign-in, a change that another site triggers is refused, and the API no
  longer reads the proxy's identity headers. `auth.local.totp = "required"` holds on the API too.
  The client address is right when a proxy adds its own `X-Forwarded-For` line. The request log
  masks ping keys and one-time links. A key revoked on the host stops at once.
- **Security: what others can see and claim.** Viewers and read-only keys see a check's headers,
  body and TCP `send` masked. A status page can no longer claim vink's own host name, and tries at
  its password are limited. `allow_private_targets = false` now works behind a proxy; vink must be
  able to resolve the target itself.
- **Alerts keep flowing.** Fifty alerts waiting on a channel that failed could stop every alert of
  the instance; that is fixed. Channels are sent to side by side, so a slow one delays only itself.
- **Alertmanager** no longer reports a recovery after five minutes while the monitor is still down,
  and the recovery now resolves the alert.
- **Checks.** A target that hangs no longer delays the other checks. A `Host` header on an HTTP
  check is used. ICMP works with `CAP_NET_RAW` alone. When runs overlap, `max_runtime` still covers
  the one that is left.
- **Status pages on their own host** work when vink lives under a path, password form included.
- **API.** `PATCH /monitors/{slug}` replaces each field it names as a whole and answers 400 to an
  unknown one. `GET /incidents` has a cursor.
- **Metrics (breaking).** `vink_pings_total` and `vink_checks_total` have an `org` label.
- **`vink run` starts the job when vink is down**, also when it has to look up the ping key first.
  Pings through a context work again after the ping key was rotated.
- **New commands.** `vink admin org set` (name and quotas), `org rm`, `user disable` and
  `user enable`. `vink ctx add --key-stdin` keeps the key out of the shell history. Shell
  completion works with org and admin keys.
- **CLI fixes.** `--context` wins over `VINK_SERVER` and `VINK_KEY`. A mistyped subcommand exits 1.
  `vink ls --json` lists every monitor, not only the first 200. `vink check` waits for a slow
  target, and its result is kept if you interrupt it; past 45 seconds the API answers 202 and the
  check goes on. Tables line up in colour. Files with secrets that the CLI writes, its contexts
  file included, are readable by their owner alone. `logs --follow` survives a short outage and
  prints JSON with `--json`. `--quiet` silences the tables of every read command. An API rate limit
  exits with code 2.
- **Apply files.** A `${VAR}` made of digits, or with `: ` or ` #` in it, arrives unchanged, and
  `$${VAR}` is a literal `${VAR}`. **Breaking:** a variable is one value, so it can no longer hold
  a list or a block of YAML.
- **`vink ctx ls --json` (breaking)** uses snake_case names like every other `--json`.
- **The monitor form keeps your settings.** A save no longer drops what the form does not show,
  such as an HTTP body, and a TCP check's send text keeps its line ends. Switching "Match the body"
  or "Run from" keeps what you typed. The form no longer offers OnCalendar, which vink could not
  save.
- **Web: nothing gets lost.** When your session ends or the connection drops, vink says so and keeps
  the form. A refresh no longer closes the observation you read, moves the focus or resets the
  Incidents filters, and counts, chips, badge and favicon follow the list. Search works from every
  page, Copy works over plain HTTP, and a double-click no longer confirms a delete.
- **Web: hidden tabs poll once a minute.** They were meant to stop, but kept the full pace.
- **Recovery during maintenance.** If a monitor went down before a maintenance window and recovers
  inside it, the recovery is now sent, so the alert does not stay open.
- **Owners.** Only owners and instance admins can demote or remove an owner; org admins no longer can.
- **Web: easier to use by keyboard, screen reader and phone.** Focus follows the drawer and goes to
  the first wrong field, list rows name their state, tab titles name the page, and the user menu
  fits a phone. Unknown addresses show vink's own "Not found" page.

## 0.4.0 (2026-12-10)

- **The CLI reads as wide as its key.** `vink ls` and `vink status` used to answer 403 for an org
  key. They now cover every project of the org with an org key, and every org with an instance
  admin key; `--project` and `--org` narrow them. `vink projects` lists each project with its
  monitors by state, as the web UI's projects page does.
- **Status pages in the terminal.** `vink uptime` draws a bar per monitor for the last 7, 30 or
  90 days, with its share of time up and the open and past incidents. Give it a status page's
  slug to see that page as it is set; `vink pages` lists the slugs.
- **API.** New read routes: `GET /api/v1/uptime`, and across projects
  `/api/v1/orgs/{org}/projects`, `/monitors`, `/status`, `/uptime` and `/pages`, with the same
  five under `/api/v1/admin` for instance admins. An org key may now call the org's read routes
  as well as export and apply; it still changes nothing except through apply.
- An uptime just short of 100% no longer rounds up to "100.00%".

## 0.3.0 (2026-12-09)

- **Incident notes.** People who may ack can write one line on an incident, open or resolved, up
  to 280 characters: on the incidents page, with `PUT /api/v1/incidents/{id}/note`, or with
  `vink ack <incident> --note "…"`. Status pages that list the incident show the note under the
  monitor's name; the reason vink recorded still stays inside vink. This release adds a database
  migration (`incidents.note`), applied at start as usual.
- **Bulk actions on the monitor list.** `Select` beside Create monitor opens select mode: tick
  rows (or All), then Pause, Resume, Add tag or Remove tag. Filters keep working there, so
  "filter by tag, All, Pause" is three clicks.
- **Response-time chart.** A pull monitor's drawer and history page chart the last 24 hours of
  response times, with the median and the slowest in the legend.
- **Projects overview.** `/projects` groups projects by org and shows each project's monitors by
  state, with the total across all of them in the page head.
- **A clearer project switcher.** Each org's row carries its own `+ Project` and `Settings`
  instead of a repeated block under every org, `All projects` sits at the end, and from eight
  projects up the menu starts with a "Find a project" field.
- **Fixed:** the monitor drawer's sections touched each other and list headings sat on the rule
  below them; the drawer's observations gave a time without a day; an instance admin saw every
  org's events in one org's audit log; `/projects` marked Monitors as the current section; and
  filtering the monitor list left `?partial=main` in the address bar, so a reload showed a bare
  fragment.

## 0.2.4 (2026-12-08)

- **Uptime bars are easier to read.** A 90-day bar (status pages, the monitor drawer) is now one
  thin line instead of 90 thin cells, whose uneven gaps made some cells look thicker than
  others. A late or down day stands up from the line as a mark, set apart from the green, so it
  shows by height as well as colour; days in a row in the same state join into one block. Up is
  a calmer green in every bar, so red and amber stand out. Hovering a day, or an hour in the
  24-hour bar, says when it was and how long the monitor was late or down.
- **Built with Go 1.27.4**, which fixes security issues in the standard library's `net/http`
  and `crypto/x509`.

## 0.2.3 (2026-10-09)

- **Org channels and routes.** Org admins and owners can set up alert channels and routes once
  for the whole org, under Org settings › Channels and Routes. An org route picks the projects it
  covers; with none ticked it covers every project, new ones included. Org routes fire alongside
  each project's own routes and send only to org channels. The API has them at
  `/api/v1/orgs/{org}/channels` and `…/routes`. In the org file they are top-level `channels`
  and `routes`, with a route's `projects` given by slug; `vink apply --prune` with an org file
  deletes the ones it leaves out, and a file without those keys leaves them alone.
- **Fixed: tags in the monitor list were cut off.** The tags column is wider (200px) and shows
  whole tags only; those that don't fit are left out, and hovering the cell lists them all.
- **The drawer stays beside the list on wide screens.** It docks right after the list's 1120px
  column instead of the window's edge, and from 1745px wide the list beside it keeps its tags
  and trend columns.
- **Fixed: an acked incident's "acked by" ran over its duration.** Who acked and when are now
  two lines in the row; a long name is cut with … and shown whole on hover.
- **Status pages use wide screens.** The page grows to 1480px and each group's monitors flow
  into columns (at least 440px each), so a long page is much shorter; narrow screens and phones
  keep one column.
- **Built with Go 1.27.2**, which fixes security issues in the standard library's `net/http`
  (HTTP/2) and `html/template`.

## 0.2.2 (2026-10-07)

- **Set a monitor up from its first ping.** `?create=1` takes `name`, `period` or `cron`, `tz`,
  `grace`, `tolerance`, `max_runtime` and `tags`, so a job's first ping makes the monitor it
  needs. The settings apply on create only; a ping never changes a monitor that exists, and the
  answer's `Ping-Monitor` header says `created` or `existing`. Settings vink refuses get `400`
  with the reason, and the ping is not recorded. `vink ping` and `vink run` take them as
  `--create` with `--name`, `--period`, `--cron`, `--tz`, `--grace`, `--tolerance`,
  `--max-runtime` and `--tag`. The Go module (`ping/v0.2.1`, `ping.Create(ping.Cron(…), …)`)
  and the Python package (`ping-py/v0.2.1`, `create=Create(…)`) send them too and report the
  reason of a refusal.
- **Pings on both listeners.** With `ping.listen` set, pings are now served on the main listener
  as well as on the ping listener, by one handler, so a monitor's rate limit counts them all.
  Jobs can ping around a slow proxy at `http://vink-host:8081/ping/…` while everything else keeps
  its https address, with no extra proxy rule. `ping.main = false` restores the old behaviour
  of pings on the ping listener only. The Server tab says where pings are served.
- **Fixed in the Apache example: stalls after a quiet spell.** mod_proxy reused connections vink
  had closed after 120 s idle. The example sets `ttl=60` on its `ProxyPass` lines; set it on yours.

## 0.2.1 (2026-10-06)

- **Fixed: you could not see which option was selected** in a segmented control: Access and
  Expires on the key forms, the schedule type and period, maintenance weekdays, Run from and a
  status page's Group by. The selected option is now filled with the accent colour, in light and
  dark.

## 0.2.0 (2026-10-05)

- **Org status pages.** An org's admins and owners add status pages of the org itself, under a new
  Status pages tab in org settings. A page shows monitors of the org's projects, all of them (new
  ones included) or a chosen few, one box per project or grouped by tag across them with each
  row naming its project. Its clock is the timezone its projects share, else UTC. It has the same
  address space, password, custom domain and badges as a project page; a badge takes the project,
  `/s/<slug>/badge/<project>/<monitor>.svg`, where two projects share a monitor slug. The API has
  `/api/v1/orgs/{org}/status-pages`, and an org file has a top-level `status_pages` with projects
  by slug, which `vink export --org` writes back.
- **Past incidents on status pages.** Every page, a project's or an org's, has an Incidents
  setting: the open ones (the default, as before), the open ones and those resolved in the last
  7, 30 or 90 days, or none. A past incident shows the monitor, when it started and how long it
  lasted, never the reason. It is in the settings panel, the API and apply files as `incidents`.
- **`vink admin` through a context.** `vink admin` no longer needs the server host: with an
  instance admin key in a context it runs through the new `/api/v1/admin` API, which covers
  orgs, org keys, agents, users and roles. On the host it still runs against the database file.
  The place is picked in order: `--db`, `--config`, `VINK_DB_PATH` or `VINK_CONFIG_FILE`, then
  `--context`, then a `./vink.db` here, then the current context. `-d` says which.
- **Instance admin keys.** Keys (`vka_…`) that act as an instance admin on `/api/v1/admin` and
  nothing else, read-only or read-write. They always expire, after 30, 90 or 365 days, and are
  made in a new Instance admin › API keys tab or with `vink admin key create` on the host, never
  through the API. A revoke holds at once. `[auth.admin_keys] allowed_cidrs` limits where they
  are accepted from. When their creator stops being instance admin or is disabled, they are
  revoked too. They cannot reset an instance admin's password or two-factor.
- **`vink ctx ls` shows what each key is.** New KIND and SCOPE columns: a project key for
  `homelab/prod`, an org key for `homelab`, or an admin key for the instance with its expiry.
  `vink ctx add` asks the server once and says what it found.
- **Roles set in vink.** `auth.proxy.roles` and `auth.oidc.roles` choose where people's roles
  come from: the provider's groups (`groups`, as before) or vink (`vink`), for a provider whose
  groups you cannot shape, such as AD behind Apache and Kerberos. In `vink` mode org admins add
  people by sign-in name on the Members tab, and instance admins use `vink admin user create
  --source proxy` and `user grant`, ahead of the first visit if need be. Switching to `vink`
  keeps every role the groups gave, as ordinary ones. `instance_admins` names people who are
  instance admin on first access. The Server tab shows each provider's role source. If you
  switch the proxy to `vink` in the same restart as this upgrade, list its instance admins in
  `instance_admins` for that start: earlier versions did not store the flag its admin group gave.
- **New `vink admin` commands:** `key create|ls|revoke`, `user create --source local|proxy|oidc`,
  `user demote`, and `org create --owner`.
- **Changed: `vink admin --json`.** It prints the API's snake_case shapes now, the same on the
  host and through a context, and lists as `{"items": [...]}`. The org key's plaintext is in
  `key` (was `token`).
- **Fixed: a group sync could overwrite a role set in vink.** A role given by hand in an org that
  the proxy's or OIDC's groups also cover was replaced at the next request or sign-in.
- **Fixed: the proxy admitted disabled accounts and local accounts.** A disabled account coming
  through the proxy now gets "This account is disabled"; a local account's name is sent to the
  sign-in form.
- **Fixed: member rows said the wrong provider.** A member from OIDC groups read "role from the
  proxy's groups", and the note under the list showed the default group names instead of the
  configured pattern or group map.
- **Fixed: changing a role the groups gave seemed to work.** It was undone at the next sync; it
  is refused now, with the setting to change instead.
- **Fixed: an org admin could make anyone, themselves included, an owner.** Only owners and
  instance admins grant `owner`.
- **Fixed: refusals said their kind twice.** The CLI printed "Forbidden: forbidden: …" and the
  API's problem detail began with "forbidden" or "conflict"; the detail is now the reason alone.
- **The no-access page says what is missing** for the person's provider: the configured group
  pattern or group map, a sign-out and in for OIDC, or an org admin to add them when roles are set
  in vink.
- **API Location on org routes.** Creating an agent answered with `Location:
  /api/v1/agents/{name}`; it is `/api/v1/orgs/{org}/agents/{name}`, where the agent is.

## 0.1.4 (2026-10-04)

- **Deploying under a path.** vink can live on a shared host at `https://www.example.com/vink`
  as well as at its own hostname. The path of `server.base_url` is the prefix, and a deployment
  lives at one or the other, never both. Every link, redirect, htmx attribute, static asset,
  cookie, the API's `Location` and the OpenAPI `servers` entry carry it, and the proxy forwards
  the path unchanged. A `base_url` that already carried a path while vink served at the root now
  moves vink under that path.
- **A deployment guide.** `docs/deploy.md` covers choosing the address, the proxy rules and the
  paths that must stay open, a verification checklist, a troubleshooting table and the map of
  every URL vink serves. `docs/deploy/` gains an nginx example and variants of the Traefik and
  Apache examples under a path.
- **Pinging with the ping key alone.** `vink ping` and `vink run` need no API key on a job host:
  `VINK_PING_KEY` (or `--ping-key`) and `VINK_PING_URL` (or `--ping-url`, a ping URL up to the
  key), with `VINK_SERVER` or the context's server as the address otherwise. With a ping key the
  CLI never calls the API. A read-only API key without a ping key now says how to get one.
- **`vink run` stops a job cleanly.** Ctrl-C and `SIGTERM` reach the command, which stops in its
  own way, and the finish ping reports how it ended. Before, the command was killed outright
  and the finish ping failed with it, so the run stayed open until `max_runtime` caught it.
- **Sturdier CLI pings.** `vink ping` and `vink run` send through the new Go ping module. A ping
  is tried up to three times when vink cannot be reached, answers 5xx or rate-limits it. A 413
  is sent once more with the body cut to the monitor's limit, and messages are cut on a whole
  character. The start ping of `vink run` gets one try of at most five seconds, so an outage
  holds a job up no longer than that. `-d` shows every attempt.
- **`--body -` keeps the end.** `vink ping --body -` now sends the last 64 kB of stdin instead of
  the first, the part of a log that says why a job failed.
- **Progress notes from the CLI.** `vink ping --log` sends a note, with `--msg`, `--body -` or
  both, which shows in the monitor's history and changes nothing else. `--start`, `--fail`,
  `--exit` and `--log` refuse to be combined; before, a second one was silently dropped.
- **The ping key stays out of logs.** When vink could not be reached, `vink ping` and `vink run`
  quoted the whole ping URL, key included, in errors and warnings that end up in cron mail. The
  key now reads `<ping key>` there and in `-d` debug lines.
- **Scripting docs.** `docs/heartbeats.md` has a section on the CLI in scripts: setting up a job
  host with the ping key, `vink run` in cron and systemd, every `vink ping` flag and its exit
  codes, and a bash script that reports its start, progress, outcome and log.
- **Clients for programs**, versioned apart from vink:
  - `github.com/w4jnl/vink/ping` (`ping/v0.1.0`) for Go 1.22 and later: every signal, progress
    notes, messages and bodies, runs paired by id, `Run` to wrap a job, pings by id, creating a
    monitor from its first ping, retries, the server's limits, and errors without the ping key.
  - `vink_ping` (`ping-py/v0.1.0`) for Python 3.9 and later, the same in one file, installed
    from git with pip, uv or Poetry or copied into a project. `with monitor.run():` and
    `@monitor.job` report a block or a function, an exception as a failure with its traceback,
    and `SystemExit` and `CalledProcessError` as their exit code.

  Both use the standard library only, and their READMEs are written for people and coding agents
  alike.
- **The body limit a monitor names.** When a monitor's own body limit is lower than the
  server's, the `Ping-Body-Limit` header on a 413 now reports the monitor's, so a client can cut
  its body to it and try again.
- **Which proxy a ping came through.** A ping forwarded by a trusted proxy records the proxy as
  `via` next to the client it reported, and the observation panel shows it.

## 0.1.3 (2026-10-03)

- A history page per monitor at `…/m/{slug}/history`, reached by a History button in the
  drawer: the drawer's head over the 24-hour and 90-day bars, then one timeline of observations
  and state changes newest first, grouped by day, with chips for ok, failures, runs and changes,
  a period of 24 h to 90 d or an exact window, day headings that link to their day, and an
  Older link that loads the next 50 rows as it scrolls into view. The head polls and offers a
  reload when newer rows exist. Pause, Resume and Check now work from the page.
- Observation rows open in place, in the drawer and on the history page, like the audit log's:
  a chevron at the left, and the panel shows where the ping came from (address, agent, method),
  the run, its duration and exit code, a check's detail, the whole message when the row cut it,
  and the stored body in a code box with Copy, loaded when the panel opens. The body link no
  longer leaves the page; the bare body URL still serves it as text.
- The web UI works on phones and tablets. Under 960px the drawer is the page (Close or Escape
  brings the list back); under 640px the top bar wraps into two rows, monitor and incident rows
  go two-line, settings rows wrap, forms stack their fields with the kind picker two across,
  tabs scroll sideways and the uptime bars fit; touch screens get 40px controls and 16px inputs,
  so Safari no longer zooms on focus. Wide screens show one 1120px column. The project switcher
  now sits before the section links in the top bar. Observation panels lead with the absolute
  time, and the agent drawer has a Close button.
- Alerts link to the monitor's history page instead of the drawer, so the failing ping, its
  body and the flips are one click from the email or message.
- The create form's ping URL follows the slug as you type (derived from the name when the slug
  is empty) instead of showing the example until the monitor exists.
- The history page's head shares the timeline's width, so a wide screen shows one column.
- The API takes `kind=ok|fail|run` on a monitor's observations, and its events page with
  `since`, `until` and `cursor` like observations do, answering with `next_cursor`.
- Switching a channel on or off no longer re-validates its configuration, so an SMTP channel
  can be toggled on a server that has no `[smtp] host` set; it failed with a 500.
- The Traefik and Apache deploy examples open `/static/` and `/a/` next to the status pages:
  a status page's stylesheet and the one-click acknowledgement links in alerts are anonymous
  routes too. Without them a status page renders unstyled for anyone without a session and
  the ack link bounces through the sign-in.

## 0.1.2 (2026-10-03)

- Alerts say why. A `down` caused by a ping carries the ping's `?msg=` (or, without one, the
  last 20 lines of a text body) and its exit code: as `exit` and `message` lines in every
  channel's text, as `message` and `exit_code` in the webhook payload, and as Alertmanager
  annotations. Repeats carry them too. The PagerDuty and Opsgenie templates include the message.
- Heartbeats have a `tolerance` (default `30s`, at most the grace): a ping this long after the
  deadline is still on time, and `late` starts when it runs out. A cron job that fires at its
  deadline and pings a second later no longer flaps late and back every run. The field sits
  under Advanced in the form, in the API, in `vink.yaml` and in `vink get`; the grace
  hint reads "Late at 03:00:30, down at 03:05." Existing monitors get the default.
- The drawer's 24-hour legend shows the share of the day the monitor was up, weighted by time
  like the status page. It counted cells before, so one late minute in an hour cost the whole
  hour and a monitor that was late once an hour read 0.0% up under a bar that was mostly fine.
- modernc.org/sqlite 1.60.1; the release workflow runs on actions/checkout 7 and
  docker/setup-qemu-action 4.

## 0.1.1 (2026-10-02)

- SQLite 3.53.4 through modernc.org/sqlite 1.60.0, which carries upstream's fix for a
  journal-rollback corruption after a crash during a multi-database commit.
- The release notes land on the GitHub release again; 0.1.0 came out with an empty body and
  had them set by hand.
- Build and release actions on their current majors; the CA certificates in the image come
  from Alpine 3.24.

## 0.1.0 (2026-10-02)

The first public release. Everything below exists and is covered by tests; `docs/design.md` is
the design it was built from.

- **Heartbeats**: a period or a 5-field cron schedule in the monitor's timezone, grace, a
  maximum runtime, `start`, `fail`, `log` and exit-code signals with run ids, the body of a
  ping stored up to 64 kB, `?create=1` to make a monitor from its first ping, and `vink run` to
  wrap a command between a start ping and a finish ping carrying its exit code and output.
- **Checks**: HTTP (status, body keyword or JSON path, redirects, private CA), TCP with a
  banner, DNS, TLS expiry and ICMP, on an interval with a timeout, confirm retries and
  thresholds, from the server or from a probe agent in another network.
- **One state machine** for both: new, up, late, down and paused, with incidents opened on down
  and closed on up, acknowledgements, and maintenance windows (one-off and weekly) that hold
  alerts back.
- **Alerts**: routes match tags and send down, up and late to SMTP, webhooks with templates,
  ntfy, Gotify, Matrix, Slack-compatible hooks and Alertmanager, with repeats while an incident
  stays unacknowledged, six delivery attempts with backoff, and one-click acknowledgement links.
- **Status pages** per project at `/s/<slug>`: a banner, groups by tag, 90-day bars, open
  incidents, an optional password, a custom domain, and SVG and JSON badges.
- **Teams**: orgs, projects and the roles viewer, member, admin and owner; invites by one-time
  link; quotas; an instance admin page for orgs, users and the server; sign-in with local
  accounts (two-factor with recovery codes, optional or required), trusted reverse-proxy headers
  or OpenID Connect, with groups mapped to roles; an audit log per org and for the instance.
- **Config as code**: `vink apply` and `vink export` for a project or a whole org, with a JSON
  Schema, diff, dry run and prune; importers for Healthchecks and Uptime Kuma.
- **Operations**: one binary with SQLite, `vink admin backup`, retention, Prometheus metrics,
  `/healthz` and `/readyz`, an outbound proxy and CA bundle, no outbound connection unless
  configured and an egress log to prove it, a systemd unit, a compose file, Traefik with Authelia
  and Apache with Kerberos snippets, shell completion.
