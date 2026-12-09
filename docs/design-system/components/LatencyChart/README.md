# LatencyChart

Response time of a pull monitor over a window, as one line from zero across the full width. It sits under the 24-hour uptime bar and shares its legend row, so the two read as one time axis.

**Provide** `points` as `[x, ms]` pairs, oldest first, where `x` runs from 0 (the start of the window) to 1 (now); `label` for screen readers; `legend` with three parts: the start, a summary such as `median 20 ms · max 1.2 s`, and the end. The server reduces a day of samples to at most 240 points, keeping the slowest of each slice so a spike stays visible. Server-rendered inline SVG; no charting library.

**Scale**: the bottom is always zero and the top is the slowest point, so a flat line near the top means steady, not slow. The legend carries the numbers.

**Use** in the monitor drawer and at the top of a monitor's history, for pull monitors that have samples in the window. Heartbeat monitors have no response time and show nothing here.

**Don't** colour it by state (the uptime bar above says when it was down), add axes or gridlines, or draw more than one series.
