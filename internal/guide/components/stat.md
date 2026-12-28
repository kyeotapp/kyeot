## Rules

| Rule | Why |
|---|---|
| Put the earlier value in `compare` and name it in `compareLabel`, such as "Last month". | `compare` is the value the big number is compared with; `compareLabel` says what that value is. |
| Set `better` to `down` when a falling number is good. | `better` (`up` or `down`) says which direction is good. |
| `label` and `compareLabel` also take `{"$data": path}`. | Use it when the name changes with the value. Older apps cannot draw such a block, so write a fixed name as text. |
| `showCompare: false` and `showChange: false` hide the comparison and the change. | Both are on by default. |

## Example

```json block
{ "type": "stat", "label": "This month", "unit": "KRW", "value": { "$data": "sales.month" },
  "compare": { "$data": "sales.lastMonth" }, "compareLabel": "Last month", "better": "up" }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=sales
{ "month": 1200000, "lastMonth": 950000 }
```
