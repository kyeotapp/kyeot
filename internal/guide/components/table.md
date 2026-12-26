## Rules

| Rule | Why |
|---|---|
| Use `toneBySign: true` for values that go negative. | Cells outside the first column that start with + or - are drawn in the good and bad colors. |
| Name columns in `toneColumns` to color only those. | Without it every column but the first is colored. |
| `rowLinks` has one element per row, in the order of `rows`: a link, or `null` for a row that does not open anything. | What a link may open → guide/links. |

## Example

```json block
{ "type": "table", "title": "Holdings", "columns": ["Name", "Today", "Total"], "rows": { "$data": "stock.rows" }, "toneBySign": true, "toneColumns": ["Today"] }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=stock
{ "rows": [ ["ACME", "+2.1%", "+18.4%"], ["Globex", "-0.4%", "+3.0%"] ] }
```
