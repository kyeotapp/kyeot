## Rules

| Rule | Why |
|---|---|
| Use `style: "stack"` to show shares of one whole. | It draws the shares in one bar with a dot row per item under it. The 6th item on, and "Other", are gray. |
| Give an item `"color": "neutral"` for cash. | An item `color` replaces the color the stack would give it. |
| Set `showTotal: true` for the total in large type on top. | It is off by default, in both styles. Older apps leave the total out. |
| Put a short remark in an item's `note`. | It is a light line under the name. |
| `sort: "value"` puts the largest first; `input` keeps your order. | `showValue` and `showPercent` are on by default. |

## Example

```json block
{ "type": "hbars", "title": "By kind", "unit": "KRW", "style": "stack", "items": { "$data": "assets.byKind" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=assets
{ "byKind": [ { "label": "Stocks", "value": 8200000, "note": "3 holdings" }, { "label": "Cash", "value": 1800000, "color": "neutral" } ] }
```
