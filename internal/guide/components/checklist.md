## Rules

| Rule | Why |
|---|---|
| Give an item `say`. When it reaches you, set that item's `done` and upload the bundle again. | `say` is sent to you when the user checks the item. |
| Give an item `undo` too. | `undo` is sent when the item is unchecked. Without it the item cannot be unchecked. |
| On a tick, just fix the bundle. A reply is optional. | Ticks come as a hidden conversation nobody reads, several ticks one per line → guide/actions. |
| Block `color` is the check color. | `showProgress` is on by default. |

## Example

```json block
{ "type": "checklist", "title": "Today", "items": { "$data": "habits.today" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=habits
{ "today": [ { "title": "Water 2L", "done": true, "say": "I finished: Water 2L", "undo": "Undo: Water 2L is not done" },
             { "title": "Stretch 10 min", "done": false, "say": "I finished: Stretch 10 min", "undo": "Undo: Stretch 10 min is not done" } ] }
```
