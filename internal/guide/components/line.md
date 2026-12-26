## Rules

| Rule | Why |
|---|---|
| Put each point's time in `labels` as is, for example `15:02:20`. Do not blank labels or round them to minutes to reduce ticks. | The app shows only a few ticks where the label changes, fitted to the chart width. On a tap or drag it shows that point's label and per-series values. |
| For day, week and month buttons (`ranges`, `range`) read → guide/charts. | The range rules live there. |
| Use `floor: "auto"` for values far from 0. | It starts the axis near the lowest value. `zero`, or no `floor`, starts at 0. |
| Use `split: true` when one line flattens the rest. | Each line is drawn as its own small plot, with no legend and no `guides`. |
| `guides` is `[{value, label}]`. | Dashed horizontal reference lines. `label` (default: the value) is shown on the right axis, and the guides set the axis range. |
| `marks` is `[{series, index, filled}]`. | A dot on the series named `series` at the `labels` position `index`. `filled: true` is solid (a fill), `false` is hollow. A `ranges` item may carry its own `marks` → guide/charts. |
| `markLegend` is `{filled, hollow}`. | Sample dots with text under the legend. Leave a side out to skip it. |
| Set `emptyText` for a chart that starts with no numbers. | It replaces "No data yet" while no range has a number. More → guide/empty. |

## Example

```json block
{ "type": "line", "title": "Z-score", "labels": { "$data": "flow.labels" }, "series": { "$data": "flow.series" }, "floor": "auto",
  "guides": [ { "value": 1.8, "label": "+1.8" }, { "value": -1.8, "label": "-1.8" } ],
  "marks": [ { "series": "BTC", "index": 2, "filled": true } ],
  "markLegend": { "filled": "Filled", "hollow": "Signal" } }
```

```json bundle=flow
{ "labels": ["15:02:20", "15:02:50", "15:03:20"], "series": [ { "name": "BTC", "values": [0.4, 1.1, 2.0] } ] }
```
