## Rules

| Rule | Why |
|---|---|
| Set `highlight` to how many top rows to highlight. | The default is 3. 0 highlights none. |
| Set `accent: true` on an item to force its highlight. | It is highlighted whatever its place. |
| `sort` defaults to `value` (largest first). Use `input` to keep your order. | `value` puts the largest first; `input` is the order given. |
| Put a category beside the name with item `tags`. | Tags are small chips: text, or `{label, color}`. |

## Example

For "Rank the best sellers, highlight only #1, and show the category next to each" (「많이 팔린 것 순위, 1등만 강조하고 분류를 옆에 달아 줘」):

```json block
{ "type": "rank", "title": "Best sellers", "unit": "pcs", "highlight": 1, "items": { "$data": "shop.best" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=shop
{ "best": [ { "label": "Stickers", "value": 342, "tags": ["Stationery"] },
            { "label": "Mug", "value": 128, "tags": ["Kitchen", { "label": "New", "color": "ok" }] } ] }
```
