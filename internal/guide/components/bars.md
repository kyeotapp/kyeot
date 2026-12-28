## Rules

| Rule | Why |
|---|---|
| Let the `head` carry the summary number. | Each range's `head` is drawn as the big number above the bars, so a screen that starts with `bars` still starts with its summary number. |
| For day, week and month buttons (`ranges`, `range`) read → guide/charts. | The range rules live there. |
| List in `pending` the cell numbers, from 0, whose numbers are not in yet, like `[5, 6]` for the last two days. Send 0 as the value of those cells. | Those cells are hatched with no value and left out of the total. Older apps draw the value as is. |
| Give a range that has its own `items` its own `pending`. | Such a range uses only its own `pending`. |
| Set `mark` to the number of one cell, from 0, to put a dot on it, such as today. | Older apps draw no dot. A range with its own `items` takes its own `mark`. |
| Leave `showHead` on unless a number block above already says the total. | `"showHead": false` hides the big number above the chart at rest. While the user presses or drags across the bars the app still shows that cell's label and every value beside the finger, but older apps show no value there. |
| Send real negative numbers. Never clip them to 0 and never flip the sign. | Negative values hang below a zero line. Older apps leave those bars out. |

## Example

```json block
{ "type": "bars", "title": "Daily sales", "unit": "KRW", "items": { "$data": "sales.daily" }, "pending": { "$data": "sales.pending" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=sales
{ "daily": [ { "label": "11/09", "value": 42000 }, { "label": "11/10", "value": -3000 }, { "label": "11/11", "value": 0 } ], "pending": [2] }
```
