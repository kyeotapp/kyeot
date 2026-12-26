## Rules

| Rule | Why |
|---|---|
| Give one row per item. Write `date` as `YYYY-MM-DD`. | Any other form drops that row. |
| `time` is text, shown as written. Use `HH:MM`; leave it out for an all-day item. | `HH:MM` sorts in order. No `time` means all day. |
| Set `kind`: `event` a calendar event, `todo` something the user asked you to do, `routine` a routine run. | The default is `event`. |
| `source` says where the item came from, such as "Google Calendar". `done: true` marks a finished item. | `source` is small grey text. A done row is dimmed and struck through. |
| When a "Done" or "Postpone" message of a `todo` row reaches you, fix the bundle and upload it again. | A `todo` row's sheet has "Done", sent to you at once as a hidden task with an "undo" message the user can send back, and "Postpone", which opens a draft the user sends. Hidden tasks and drafts → guide/actions. |

## Example

```json block
{ "type": "agenda", "title": "Schedule", "items": { "$data": "schedule.items" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=schedule
{ "items": [
  { "date": "2026-12-28", "time": "15:00", "title": "Dentist", "kind": "event", "source": "Google Calendar", "note": "Bring the insurance card" },
  { "date": "2026-12-28", "title": "Send the invoice", "kind": "todo", "done": false } ] }
```
