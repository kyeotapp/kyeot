## Rules

| Rule | Why |
|---|---|
| Use `scale: "diverging"` for values that go negative, such as profit and loss. | Gains are drawn in `color`, losses in `colorDown`. |
| A row's `entries` has one element per cell, in the order of `values`: `[{title, time, note}]`, or `null` for a cell with nothing. | The entries are shown when the cell is tapped. |

## Example

```json block
{ "type": "heatmap", "title": "Profit by day", "unit": "KRW", "scale": "diverging", "columns": ["Mon", "Tue", "Wed"], "rows": { "$data": "pnl.rows" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=pnl
{ "rows": [ { "label": "Week 1", "values": [12000, -4000, 0], "entries": [ [ { "title": "Sold 3 shares", "time": "10:05" } ], [ { "title": "Stop loss", "time": "14:20", "note": "-4,000" } ], null ] } ] }
```
