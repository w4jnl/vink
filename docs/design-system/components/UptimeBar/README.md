# UptimeBar

History as one cell per period: 90 days on the status page, 24 hours and 90 days (`compact`) in the drawer. A cell is the worst state seen in its period; `none` means no data.

**Provide** `days` (oldest first), `label` for screen readers ("99.94% up over 90 days"), optionally `titles` (one hover line per cell, such as "3 days ago: down 2 h") and a three-part `legend`.

**Colour** An up cell is a calm green, `--up` mixed half with `--surface`; late and down keep full `--late` and `--down`, so a problem stands out by lightness as well as hue (full `--up` and `--down` are about equally dark, which a thin cell cannot tell apart, nor can red-green colour blindness). No data is `--line`.

**Use** `track` for every 90-day bar. Its days run together as one thin line, grey where there is no data. A late or down day leaves its slot empty and stands up as a 3px mark (2px under 640px) in full `--late` or `--down`, so a problem shows by height as well as colour and never touches the green. 90 separate cells in a column of about 450px cannot all be spaced alike, and the uneven gaps read as bars of different widths; the track has no gaps.

**Use** separate cells (no `track`) for the 24-hour bar, whose cells are wide enough to keep even gaps. Cells are 2px apart with `radius-xs`-scale corners, 1px apart under 640px. The full-height bar (28px) is only on the status page; `compact` is 16px.
