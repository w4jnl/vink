# IncidentRow

One incident: monitor, reason, when it opened, how long, and what happens next. Open incidents come first with an Ack button; acked ones say who acked over when, on two lines (a long name is cut with …, its `title` says it whole); resolved ones are muted with the up glyph.

**Provide** `state` (`open`, `acked`, `resolved`), `name`, `slug`, `href` (the monitor), `reason`, `opened` (relative, with `openedAbs` on hover), `duration`, `ackedBy` and `ackedAt`, or `resolved`.

**Use** 44px rows like the monitor list; under 640px a row is two lines, glyph, name and the action above (who and when acked on one line), reason and the opening clock below, the duration left out. Ack posts with htmx and swaps the row; acking silences repeats but keeps the incident open until the monitor is up. `id` tells the rows apart when the list refreshes, so focus stays on the same incident.

**Note**: people who may ack can write one line about an incident, open or resolved, up to 280 characters: what is going on, or what it was. It sits under the row in muted text with an `Edit note` link; an open incident without one offers `Add a note` there, a resolved one a small `add note` under its resolved time, so a quiet list stays one line per row. The link reloads the page with that row's form open in place (`noteAction`): the field, Save, Cancel and the hint that status pages show it. The page does not poll while a form is open. Saving an empty field clears the note.

**Where it shows**: here, in the API (`note` on an incident), and on every status page that lists the incident, open or past, under the monitor's name. The reason vink recorded stays inside vink; the note is the only text about an incident that the public sees, and only because someone wrote it.
