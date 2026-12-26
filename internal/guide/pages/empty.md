# Empty blocks: hide them or say why

Use this page when: a block can be empty (no rows yet, a value not in yet) and you decide whether it disappears or shows a line of text.
Not for: chart cells whose numbers are not in yet (`pending`) → guide/charts; a wrong path that draws "—" → guide/data; what a button does → guide/actions.

## Steps
1. **Decide per block: hide it, or keep it with a line of text.** Hide a block that matters only when it has rows (alerts, "to check" lists). Keep a block the user expects to see, and say why it is empty and what fills it.
   Check: every block that can be empty has one of the two.
2. **Add the property from the Reference table.**
   ```json block
   { "type": "list", "title": "Open to-dos", "items": { "$data": "todos.items" }, "emptyText": "Nothing left for today" }
   ```
   Visible strings in examples are English samples: write them in the user's language.
   ```json block
   { "type": "list", "title": "To check", "items": { "$data": "todos.alerts" }, "hideWhenEmpty": true }
   ```
   Check: the text is in the user's language and names what fills the block.
3. **Upload the screen.**
   ```call ui.put
   <the whole screen spec, with these blocks among its blocks>
   ```
   Check: the ack is ok. Read its `reason`. In a conversation the screen is kept as a preview: check it before you tell the user → guide/check-screen.

## Reference
| Property | On | Effect |
|---|---|---|
| `"hideWhenEmpty": true` | Any block | The block disappears, title and all, when its list is empty or its `$data` is missing |
| `"hideWhenData": "<bundle name>"` | Any block | The block disappears once that bundle has been uploaded (a "fill me in" button) |
| `"hideWhenFilled": "<bundle>.<key>"` | Any block | The block disappears once that value is filled: a list with items, a non-empty text, a number, `true`. Example: a turn-on entry row hidden by `reading.rules` |
| `"showWhenFilled": "<bundle>.<key>"` with `hideWhenEmpty` | Any block | Keeps the empty block (its `emptyText`) on screen while that value is filled |
| `emptyText` | `list` | One line shown instead of the empty block |
| `emptyText` | `spark` | Replaces "—" while `value` is null and `values` has no number yet |
| `emptyText` | `line`, `area` | Replaces "No data yet" while no range has a number |
| `"emptyTitleOnly": true` | `list` | Draws only the title row while the list is empty |
| `"titleStatus": "Off"` | `list` | Short state text before the title row chevron |

A turn-on entry is one quiet title row: a `list` with `emptyTitleOnly`, a `titleStatus` such as "Off", and a `link` that opens the turn-on sheet.

```json block
{ "type": "list", "title": "Recommended", "items": { "$data": "reading.picks" },
  "emptyTitleOnly": true, "titleStatus": "Off", "emptyText": "Auto picks are off",
  "link": { "title": "Auto picks", "sheet": [ { "type": "text", "text": "Turn on auto picks to get two or three new articles a day." } ] } }
```

## Rules
| Rule | Why |
|---|---|
| When a part can be empty, say why and what to do next with `emptyText` on `list`, `line`, `area`, `spark` | A bare "—" or blank card reads as broken |
| Add a `button` or `refresh` right below an empty part only when pressing it fills that part | A control that does not fill it is clutter, and the user reads it as broken |
| Keep an `emptyText` beside `emptyTitleOnly` and `titleStatus` | Older apps do not know them and draw the empty text |
| Use `hideWhenEmpty` for blocks that show only when there is a problem | An empty alert list would say nothing |
| Keep at least one block that stays when everything is empty; do not give every block `hideWhenEmpty` | A screen with every block hidden is blank, and a blank tab reads as broken |
| On a first day with no value, send `null`, not 0, so `emptyText` shows | 0 would be drawn as a real number |

## Next
| If | Read |
|---|---|
| The block is empty because the path is wrong | → guide/data |
| The retry control below an empty part | → guide/refresh |
| What the turn-on row's sheet opens | → guide/links |
| A template's own empty-state rules (reading, tracker) | → guide/template/reading, → guide/template/tracker |
| All properties of the block | → guide/component/list, → guide/component/spark |
