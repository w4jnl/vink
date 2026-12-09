# Menu

The popover panel of the two `<details>` in the top bar: the project switcher and the user menu (Account, Instance admin, API reference, Sign out). It is the only popover in vink.

**Provide** `filter` (the field's placeholder, or nothing for no field) and `groups`: `{ label, role, actions: [{ label, href }], items: [{ label, href, current, meta, quiet }] }`. `meta` is trusted HTML, usually `StateCounts({ problems: true })`; `quiet` items are actions rather than places. Groups are separated by a hairline.

**The switcher** has one group per org. Its label row reads the org, the viewer's role beside it and, for admins and owners, the org's two actions at the right: `+ Project` and `Settings`. They sit on the org's own row so nobody has to work out which org they belong to; a viewer's org has none. The projects follow with their problems. One last group holds `All projects` with their number, when there is more than one. From eight projects up the menu starts with a `filter` field ("Find a project"): typing narrows the projects, the start of an org's name keeps all of its projects, Enter opens the first one left. It takes the focus when the menu opens with a mouse or keyboard, not on touch, and without JavaScript it is an inert field over the full list.

**Use** through `TopBar({ menu, userMenu, open })`. The menus are native `<details>`, so they open without JavaScript; `wire()` closes the other one, closes on Escape and on a click outside. Items and actions are links, so every entry is a page load. On phones the panel is capped at the viewport width, long labels ellipsize and the actions grow to a finger's size.

**Don't** put forms or destructive actions in a menu, repeat an org's actions as items under its projects, give a group more than two actions, or add a third popover. An open menu and the drawer are the only things that cast a shadow.
