## Rules

| Rule | Why |
|---|---|
| For day, week and month buttons (`ranges`, `range`) read → guide/charts. | The range rules live there. |
| List in `pending` the cell numbers, from 0, whose numbers are not in yet, like `[5, 6]` for the last two days. Send 0 as the value of those cells. | Those cells are hatched with no value and left out of the total. Older apps draw the value as is. |
| Give a range that has its own `labels` its own `pending`. | Such a range uses only its own `pending`. |
| Leave `showHead` on unless a number block above already says the total. | `"showHead": false` hides the big number above the chart at rest. While the user presses or drags across the bars the app still shows that cell's label and every value beside the finger, but older apps show no value there. |
| Send real negative numbers. Never clip them to 0 and never flip the sign. | A stack piles its losses down from 0 and its total is the net. Older apps leave those bars out. |

## Example

```json block
{ "type": "stackbars", "title": "Sales by channel", "unit": "KRW", "labels": { "$data": "sales.labels" }, "series": { "$data": "sales.series" }, "pending": { "$data": "sales.pending" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=sales
{ "labels": ["11/09", "11/10", "11/11"],
  "series": [ { "name": "App Store", "values": [30000, 28000, 0] }, { "name": "Refunds", "values": [-2000, 0, 0] } ],
  "pending": [2] }
```
