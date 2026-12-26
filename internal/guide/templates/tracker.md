## Rules

| Rule | Why |
|---|---|
| Never ask the user for a key or token. | Kyeot only draws; keys stay on your side. |
| Never offer a number that needs the app's own users to consent before it can be counted (analytics shared by device owners), not even as an alternative. | It needs their consent. |
| Do not make a slot for a number nothing can read. Say so and offer numbers you can read. | It stays empty. |
| Ask what to watch and where to read it, then make one daily routine → guide/schedule. | Read daily. |
| Keep `history`, one row a day: `{"d": "2026-12-08", "<name>": <total>}`. Each run: read `data.metrics.value.history` with `ui.list`, replace today's row, rebuild `cards`, `trend`, `totals` from it, put the whole bundle. | A put replaces the whole bundle → guide/data. Today's numbers alone erase every earlier day. |
| Past one year, merge older rows into one per week (`"w": "2026-W49"`). | Keeps the bundle far under `limits.maxDataBytes`. |
| `cards`: up to 4. `values`: the last 30 days, oldest first. | A slot past the list's end is hidden. |
| `source`: one row `{label: "Source", value: "GitHub owner/repo, daily at 9 AM"}`. | Where they come from. |
| A number that is better when it goes down (open issues, error responses) goes in `totals`. | A `spark` slot colors its change as if up were good. |
| `trend`: build three ranges: `30d` daily, `12w` 12 weekly, `1y` 52 weekly points (counts: weekly sum; totals: week-end value). | The app does not compute ranges from `history`. |
| Running total (downloads, stars): daily increase = today's total − yesterday's. First day: `"value": null`, `"values": [null]`. | Slot: "First value comes tomorrow". Trend: "The trend starts tomorrow". |
| Negative increase: use today's total. Never draw a negative count. | The counter started over (new release file, reset). |
| A day you could not read is `null`, not 0. Then compare with the last total you read. | The line breaks instead of dipping to zero. |
| GitHub release downloads: add the same-named asset over every release. | GitHub counts per release. |
| Source unreadable (expired token, rate limit): do not touch `metrics`. `data.put` this as `metrics-check`, and `{"items": []}` once it reads again. | `updatedAt` must keep saying when they were last read. "What to check" shows only while the list has rows. |

```json bundle=metrics-check
{ "items": [ { "label": "GitHub numbers", "state": "warn", "note": "Couldn't read today; showing yesterday's" } ] }
```
