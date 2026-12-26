# Charts: period buttons, cells not in yet, losses, tick labels

Use this page when: a chart needs day, week, month buttons, has days whose numbers are not in yet, shows values that go negative, or you are writing time labels for a line.
Not for: picking a chart type or its full property list → guide/components; a chart that can be empty → guide/empty; reloading the numbers → guide/refresh.

## Steps
1. **Give the chart `ranges` when the user wants to switch periods** ("a return chart I can see by day, week, and month"). `line`, `area` and `stackbars` take 2 to 6 ranges of `{key, label, labels, series, head, stats}`. On `bars` a range holds `items` in place of `labels` and `series`: `{key, label, items, head, stats}`. `range` is the key shown first.
   ```json block
   { "type": "line", "title": "Return", "unit": "%", "labels": ["11/1", "11/30"], "series": [{ "name": "Me", "values": [0, 8.4] }],
     "range": "month",
     "ranges": [
       { "key": "week", "label": "Week", "labels": ["11/24", "11/30"], "series": [{ "name": "Me", "values": [6.4, 8.4] }], "stats": [{ "label": "Trades", "value": 14 }] },
       { "key": "month", "label": "Month", "head": { "label": "Market value", "value": 12524000, "unit": "KRW", "change": "+₩974,000 8.4%" } }
     ] }
   ```
   Visible strings in examples are English samples: write them in the user's language.
   Check: the block still has its own `labels` and `series` (`items` on `bars`), and `range` names one of the keys.
2. **Mark cells whose numbers are not in yet with `pending`,** and send real negative numbers for losses. Details are in the Reference table.
   Check: every `pending` cell has the value 0, and no loss was clipped or flipped.
3. **Upload the screen.** When the ranges come from a bundle (`"ranges": { "$data": "revenue.ranges" }`), upload the bundle first → guide/data.
   ```call ui.put
   <the whole screen spec, with the chart among its blocks>
   ```
   Check: the ack is ok. Read its `reason`. In a conversation the screen is kept as a preview: check it before you tell the user → guide/check-screen.

## Reference
| Property | On | What it does |
|---|---|---|
| `ranges` | `line`, `area`, `bars`, `stackbars` | Period buttons under the chart. A range without its own `labels` and `series` (`items` on `bars`) uses the block's |
| `head` `{label, value, unit, change}` in a range | same | Puts a different big number on top, such as market value with `"change": "+₩974,000 8.4%"`. Without it the head is the range's last value and its change |
| `stats` in a range | same | Up to 4 `{label, value, unit}`: a row of numbers under the chart that changes with the range |
| `range` | same | The key shown first. The user's pick is kept on the phone |
| `pending` | `bars`, `stackbars`, `groupbars`, and inside each range of `bars`, `stackbars` | Cell numbers, from 0, whose numbers are not in yet, like `[5, 6]` for the last two days. Those cells are hatched with no value and left out of the total. A range with its own `items` or `labels` uses only its own `pending` |
| `"showHead": false` | `bars`, `stackbars`, `groupbars` | Hides the big number above the chart at rest. While the user presses or drags across the bars, the app still shows that cell's label and every value beside the finger |
| Negative values | `bars`, `stackbars`, `groupbars` | Hang below a zero line. A stack piles its losses down from 0 and its total is the net |
| `"scale": "diverging"` | `calendar`, `heatmap` | Colors gains and losses differently |
| `"valueTone": "sign"` | `list` rows | + in the good color, - in the bad color |
| `"toneBySign": true` | `table` | + and - cells in good and bad colors |
| `labels` | `line`, `area` | The app shows only a few ticks where the label changes, fitted to the chart width. A tap or drag across the chart shows that point's label and per-series values |

## Rules
| Rule | Why |
|---|---|
| Keep the block's own `labels` and `series` (`items` on `bars`) beside `ranges` | Older apps draw only those |
| Send 0 as the value of a `pending` cell | Older apps draw the value as is |
| Leave the head on unless a number block above already says the total | Older apps show no value while pressing when `showHead` is false |
| Send real negative numbers: never clip them to 0 and never flip the sign | The chart draws losses below the zero line itself; older apps leave those bars out |
| In `labels` of `line` and `area`, put each point's time as is (for example `15:02:20`). Do not blank labels or round them to minutes to reduce ticks | The app thins the ticks itself and shows the exact label on touch |
| For values that go negative, use `scale`, `valueTone` or `toneBySign` from the table | They draw gains in the good color and losses in the bad color |

## Next
| If | Read |
|---|---|
| The chart may have no data yet | → guide/empty |
| The ranges come from a bundle and the paths are unclear | → guide/data |
| The summary number above the bars, block order | → guide/new-screen |
| All properties and limits of one chart | → guide/component/line, → guide/component/bars, → guide/component/stackbars |
