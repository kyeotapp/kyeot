# Links: what a tap on a block or a row opens

Use this page when: tapping a block, a row, or a chart should open another screen, a bottom sheet, or a web page.
Not for: a button that sends a message → guide/actions; where a screen sits (tab bar, outside, hidden) → guide/place; deleting a screen that links point to → guide/remove.

## Steps
1. **Pick the target from the Reference table.** A sheet suits a short detail (a few numbers, one list). A screen id suits a long detail or one worth keeping.
   Check: the target is a row of the table.
2. **For a detail screen, upload it first and hidden.** A hidden screen is shown nowhere and opened only by links.
   ```call ui.put place=hidden
   { "version": 1, "id": "cost-detail", "title": "Cost detail", "icon": "chart.bar",
     "blocks": [ { "type": "bars", "title": "Costs, last 7 days", "items": { "$data": "deck.costs.daily" } } ] }
   ```
   Visible strings in examples are English samples: write them in the user's language.
   Check: the ack is ok.
3. **Add `link` to the block or the row on the summary screen, and upload that screen.**
   ```json block
   { "type": "bars", "title": "Costs, last 7 days", "items": { "$data": "deck.costs.daily" },
     "link": { "to": "cost-detail" } }
   ```
   ```call ui.put
   <the whole summary screen spec, with the link on its block>
   ```
   Check: the ack is ok. Read its `reason`. The screen id in `to` exists. In a conversation the screen is kept as a preview: check it before you tell the user → guide/check-screen.

## Reference
| `link` | Opens |
|---|---|
| `{"to": "costs"}` | Costs. `"period"` sets `day`, `week`, or `month` |
| `{"to": "routines"}`, `{"to": "rooms"}` | Routines, rooms |
| `{"to": "approvals"}` | Approval requests |
| `{"to": "<screen id>"}` | Another screen of this agent |
| `{"to": "<screen id>", "as": "sheet"}` | That screen's blocks in a bottom sheet |
| `{"sheet": [blocks], "title": "…"}` | These blocks (1 to 20) in a bottom sheet. `title` is 1 to 40 characters |
| A web address | Not directly. A plain `"https://…"` or `{"url": …}` is rejected in a spec; in a bundle it is saved with a warning and does not open. A `link` block inside a sheet opens it (example below) |

A row that opens a web page, as it sits in a bundle:

```json
{ "title": "Example article", "link": { "title": "Example article", "sheet": [ { "type": "link", "title": "<user's language>", "url": "https://example.com/a" } ] } }
```

A built-in screen opened with a period:

```json block
{ "type": "bars", "title": "Costs, last 7 days", "items": { "$data": "deck.costs.daily" },
  "link": { "to": "costs", "period": "week" } }
```

| Where `link` goes | Which |
|---|---|
| On the block | Most components with a title or name. `text`, `button`, `divider`, `link` take none |
| On each item | `list`, `rank`, `stats`, `hbars`, `funnel`, `keyvalue`, `status`, `timeline`, `checklist`, `badges`, `connections` |

The built-in screens (`costs`, `routines`, `rooms`, `approvals`) open from links even when they are not in the tab bar → guide/place. A screen link inside a sheet closes the sheet and stacks the screen.

## Rules
| Rule | Why |
|---|---|
| Never put a sheet inside a sheet | It is rejected |
| When a list has too many rows for one screen, show the few that matter and link to a screen with the rest | All rows are drawn one under another, and the user scrolls past everything else |
| Do not build and upload the built-in screens (`costs`, `routines`, `rooms`, `approvals`) yourself. Costs blocks (`period`, `budget`, → guide/component/period) may stand on any tab | The app already has the screens and links open them |
| Open a web address only through a `link` block inside a sheet | A bare address in `link` is rejected in a spec and does not open from a bundle |
| Make a detail screen reached from a summary screen with `place=hidden` → guide/place | It is opened only by its link and takes no tab slot |
| Before a screen is deleted, fix the `link`s on other screens that point to it → guide/remove | A link to a deleted screen stops opening anything |
| Uploading again without `place` keeps the current place → guide/place | A detail screen stays hidden when you edit it |

## Next
| If | Read |
|---|---|
| The user wants the detail screen in the tab bar too, or the tabs are full | → guide/place |
| A button should open a screen or sheet (`open`, `sheet`) | → guide/actions |
| A calendar cell or an agenda row opens its own detail | → guide/component/calendar, → guide/component/agenda |
| A screen that links point to is being deleted | → guide/remove |
