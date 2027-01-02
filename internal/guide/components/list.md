## Rules

| Rule | Why |
|---|---|
| For a list the user keeps notes in (`notes: true`) read → guide/notes. | Its rows are saved another way, and `notes` cannot be used with `remove`. |
| `remove` is a message with `{title}` in it. When it reaches you, upload the bundle again without that row. | The user can swipe a row away. After a 6-second undo window the message, with `{title}` replaced by the row title, comes to you as a hidden task. Without `{title}` the spec is rejected: you could not tell which row went. |
| Use `valueSize: "big"` for a bigger value. | It draws the value 17px bold. |
| Item `color` colors the value on the right. Item `valueTone` is `ok`, `danger`, or `sign`. | `sign` draws + as good and - as bad: use it for values that go negative. |
| Item `alert` is `{text, tone}`, `tone` `danger` or `warn`. | It is a third line that points at a problem. |
| Put why a row was picked, such as a recommendation, in item `reason` (one line). Keep `subtitle` too. | `reason` is shown instead of `subtitle`, which stays for topic filtering and search. |
| Item `topic` is one topic name. Only the reading tab uses it: read → guide/template/reading. | The row does not show it. |
| Use `fold: "open"` (or `"closed"` to start folded) on a long list that pushes the blocks under it off the screen. It needs a `title`, and a list the user keeps notes in cannot take it. | The user gets a fold button on the title row. The phone remembers their choice, so you never upload it. Older apps always draw the rows. |
| For `emptyText`, `emptyTitleOnly` and `titleStatus` read → guide/empty. | The empty-list rules live there. |

## Example

```json block
{ "type": "list", "title": "To buy", "valueSize": "big", "items": { "$data": "shopping.items" },
  "remove": "Take \"{title}\" off my shopping list", "emptyText": "Things you ask me to buy show up here" }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=shopping
{ "items": [ { "title": "Coffee beans", "subtitle": "Kitchen", "value": "-18,000", "valueTone": "sign", "tags": ["Weekly"] },
             { "title": "Printer ink", "subtitle": "Office", "value": "-32,000", "valueTone": "sign", "alert": { "text": "Out of stock at the usual shop", "tone": "warn" } } ] }
```
