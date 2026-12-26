## Rules

| Rule | Why |
|---|---|
| Write `date` as `YYYY-MM-DD`. | Any other form drops that item. |
| Set `days` (1–371) to the period in the title: "Last 14 days" → `14`. | It is the period to draw, ending at the last date. 6 weeks or less draws big cells, 7 per row; longer periods draw a small weekday × week grid. |
| Put what was done that day in `entries`: `[{title, time, note}]`, up to 50. | Tapping a cell shows only that date's `entries`. A date with only `value` shows the date and the count, with no reason listed, so a calendar that looks right can still give empty taps. |
| `value` may be left out when `entries` is there. | The count of `entries` is used. |
| Before reporting a calendar as done, read it back with `ui.list` and confirm that each date the user expects to explain has a non-empty `entries`. | The spec alone does not show whether taps are empty. |
| Build `entries` only from real records of that day. Copy titles and times from the source. Never copy placeholder text from the existing bundle (sample subtitles, example notes) into `note`. | The tap lists them as what happened on that date. |
| To change one date, read the current bundle, change only that date's keys, and send the whole bundle back → guide/data. | Sending only the changed date drops every other date. |
| Use `scale: "diverging"` for values that go negative. | Gains are drawn in `color`, losses in `colorDown`. |

## Example

```json block
{ "type": "calendar", "title": "Last 14 days", "days": 14, "items": { "$data": "habits.days" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=habits
{ "days": [
  { "date": "2026-11-24", "value": 2, "entries": [ { "title": "Water 2L", "time": "21:10" }, { "title": "Stretch 10 min", "time": "07:30", "note": "morning" } ] },
  { "date": "2026-11-25", "value": 1, "entries": [ { "title": "Read 20 pages", "time": "23:05" } ] } ] }
```
