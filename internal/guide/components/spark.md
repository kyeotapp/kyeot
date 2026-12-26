## Rules

| Rule | Why |
|---|---|
| Set `emptyText` on a slot that has no value on its first day, such as a daily increase. | It replaces "—" while `value` is null and `values` has no number yet, for example "First value comes tomorrow". More → guide/empty. |
| `label` and `unit` take `{"$data": …}`. | The slot name and unit then come from the bundle, so adding a slot is a bundle change, not a spec change. |
| In a spec you build yourself, write a fixed slot name as plain text in `label`. | Older apps draw a `spark` with a `{"$data"}` name as an "update the app" card. |

## Example

```json block
{ "type": "spark", "label": "Stars", "unit": "per day", "value": { "$data": "repo.stars.value" }, "values": { "$data": "repo.stars.values" }, "emptyText": "First value comes tomorrow" }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=repo
{ "stars": { "value": 12, "values": [8, 15, 12] } }
```
