## Rules

| Rule | Why |
|---|---|
| Keep numbers out of the spec. It holds only placeholders; the numbers live in the `revenue` bundle. | Every `revenue` bundle uses this one shape, so the same spec draws any of them. |
| Put the summary number in each range's `head`. | The `head` is drawn as the big number above the bars, so the screen starts with its summary number without a separate number block. |
| When the refresh `say` reaches you, recompute the numbers and upload only the `revenue` bundle. Leave the spec alone. | On a tap the `say` comes to you at once and the screen waits for the bundle → guide/refresh. |
| Write `title`, `label` and `say` in the user's language → guide/start. | For a Korean-speaking user the same spec uses `"title": "수익"`, `"label": "이번 달"`, `"say": "수익 탭 숫자 지금 다시 계산해 줘"`. |

## Example

Bars with day and month buttons (this month 1,200,000 KRW, up from 950,000), bars by source, and a recalculate button.

```json spec
{ "version": 1, "id": "revenue", "title": "Revenue", "icon": "chart.line.uptrend.xyaxis", "blocks": [
  { "type": "bars", "unit": "KRW", "items": { "$data": "revenue.ranges.0.items" }, "ranges": { "$data": "revenue.ranges" }, "range": "month" },
  { "type": "hbars", "title": "By source", "unit": "KRW", "items": { "$data": "revenue.bySource" } },
  { "type": "refresh", "label": "Recalculate now", "say": "Recalculate the revenue tab numbers now", "data": "revenue" } ] }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=revenue
{ "ranges": [
    { "key": "day", "label": "Day", "items": [ { "label": "11/09", "value": 42000 }, { "label": "11/10", "value": 51000 }, { "label": "11/11", "value": 38000 } ],
      "head": { "label": "Yesterday", "value": 38000, "unit": "KRW", "change": "-13,000 25%" } },
    { "key": "month", "label": "Month", "items": [ { "label": "Oct", "value": 950000 }, { "label": "Nov", "value": 1200000 } ],
      "head": { "label": "This month", "value": 1200000, "unit": "KRW", "change": "+250,000 26%" } } ],
  "bySource": [ { "label": "App Store", "value": 800000 }, { "label": "Ads", "value": 400000 } ] }
```
