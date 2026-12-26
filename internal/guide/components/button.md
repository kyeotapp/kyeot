## Rules

| Rule | Why |
|---|---|
| For what a tap does (`say`, `quiet`, `undo`, `chat`, `open`, `sheet`) read → guide/actions. | The sending rules live there. |
| For a button that reloads numbers use `refresh`, not `button` → guide/refresh. | A `button` with `say` opens a conversation draft and leaves the screen. |
| Never use a `chat` or `say` button to add an item to a list (a note, a link, a to-do) → guide/no-fit. | That page says what to do instead; what each tap does is on → guide/actions. |
| Give a button `say`, `open`, or `sheet`. `open` and `sheet` do not go together, and `as` goes only with `open`. | The deck rejects the other combinations. |
| Keep a `say` beside `open` or `sheet`. | Older apps act on the `say`. |
| `quiet`, `undo` and `sentText` go only on a button with `say` and no `open` or `sheet`; `undo` and `sentText` need `quiet: true` → guide/actions. | The deck rejects them elsewhere. |
| `sentText` is one line, 80 characters, such as "Auto picks turned off". | It replaces the "Sent to the agent" notice. |
| For a quiet entry such as a turn-on row, use `size: "small"` with `note` (one line, 80 characters). | `small` draws a small centered pill instead of a full-width button. `note` adds a small grey line under it. |
| `kind` is `accentSoft`, `primary`, `tonal`, or `danger`. | Without `kind` the button has the default look. |

## Example

```json block
{ "type": "button", "label": "How this is counted", "kind": "tonal", "size": "small", "note": "Counted once a day",
  "say": "How are the orders counted?",
  "sheet": [ { "type": "text", "text": "Orders are counted once a day at 9 AM." } ] }
```
Visible strings in examples are English samples: write them in the user's language.
