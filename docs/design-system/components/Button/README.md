# Button

A 32px action: `quiet` by default, `primary` for the one main action in a view, `danger` for destructive actions.

**Provide** `label` (a verb that says what happens: "Pause", "Check now", "Delete monitor"), `variant`, and for destructive actions `confirm` with the second-step text.

**Use** at most one primary per view (Create monitor, Save). Destructive actions never open a modal: the first click arms the button (`data-armed`, filled `down`, label becomes the confirm text), a second click within 4 s performs it, otherwise it disarms. Clicks in the first half second do not count, so a double-click never deletes.

With `href` it renders an `<a class="vk-btn">` (Create monitor, Cancel, Open); `type: 'submit'` for form buttons; `block` fills the width (the sign-in card).

While its request runs a button carries `aria-busy="true"`: dimmed, and a second click does nothing. It is not `disabled`, which would drop the focus.

**Don't** use icons without words, or `primary` for Delete.

```html
<button type="button" class="vk-btn vk-btn--danger" data-confirm="Really delete?">Delete monitor</button>
```
