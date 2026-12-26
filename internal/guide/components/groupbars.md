## Rules

| Rule | Why |
|---|---|
| List in `pending` the cell numbers, from 0, whose numbers are not in yet, like `[5, 6]` for the last two days. Send 0 as the value of those cells. | Those cells are hatched with no value and left out of the total. Older apps draw the value as is. |
| Leave `showHead` on unless a number block above already says the total. | `"showHead": false` hides the big number above the chart at rest. While the user presses or drags across the bars the app still shows that cell's label and every value beside the finger, but older apps show no value there. |
| Send real negative numbers. Never clip them to 0 and never flip the sign. | Negative values hang below a zero line. Older apps leave those bars out. |
| `groupbars` has no `ranges`. For period buttons use another chart → guide/charts. | The catalog gives `ranges` to `bars`, `stackbars`, `line` and `area` only. |

## Example

```json block
{ "type": "groupbars", "title": "This week and last week", "unit": "KRW", "labels": { "$data": "sales.labels" }, "series": { "$data": "sales.series" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=sales
{ "labels": ["Mon", "Tue", "Wed"],
  "series": [ { "name": "This week", "values": [42000, 51000, 38000] }, { "name": "Last week", "values": [40000, 47000, 41000] } ] }
```
