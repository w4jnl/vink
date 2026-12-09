# BulkBar

The actions over the monitor list in select mode: `All`, `Pause`, `Resume`, and a tag field with `Add tag` and `Remove tag`.

**Select mode** is the monitor list at `?select=1`, opened with the `Select` button beside Create monitor (for people who can edit). There every row is `MonitorRow({ pick: true })`: a `<label class="vk-pick">` around a checkbox and the row's cells, so a click anywhere on the row ticks it and nothing opens the drawer. The rows and this bar share one `<form method="post">`; each button submits its `action` (`pause`, `resume`, `tag-add`, `tag-remove`) with the ticked `slug` values and the `tag` field. The list does not poll while selecting, so ticks are never lost under the pointer.

**Provide** nothing. In select mode the page head shows `Done` in place of Select and Create monitor: the link back to the plain list, keeping its filters.

**Behaviour**: `All` ticks or clears every row shown (`wire()`; without JavaScript it does nothing and rows are ticked one by one). After an action the page comes back in select mode with an ok `Notice` that says what happened ("Paused 3 monitors."); with nothing ticked, or a tag that is not valid, an error `Notice` and no change. Filters stay as they were, so "filter by tag, All, Pause" is three clicks.

**Don't** put Delete here (deleting stays a two-step action in each monitor's edit form), or show the bar outside select mode.
