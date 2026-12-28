## Rules

| Rule | Why |
|---|---|
| Use `style: "tiles"` for a big number and a small unit in a tile per item. | `row`, the default, puts the items on one line. |
| `color` and `decimals` on an item apply to that item only. | They override the block's `color` and `decimals`. |
| Put `text` on an item to show it as is, like `"3.8M"`. Send `value` too. | It replaces the value and unit. Older apps draw `value` and `unit`. |

## Example

```json block
{ "type": "stats", "style": "tiles", "items": { "$data": "shop.today" } }
```

```json bundle=shop
{ "today": [ { "label": "Orders", "value": 14, "unit": "pcs" }, { "label": "Visits", "value": 3800000, "text": "3.8M" }, { "label": "Refund rate", "value": 1.5, "unit": "%", "decimals": 1, "color": "warn" } ] }
```
Visible strings in examples are English samples: write them in the user's language.
