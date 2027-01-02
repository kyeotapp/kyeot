# Tabs built through conversation

**English** · [한국어](agent-ui.ko.md)

In the kyeot app, users create new tabs just by talking to an agent. They fill each tab with the parts they want and connect data to it. For example, a user who earns money from apps and ads can say "Make a tab that shows App Store sales and ad revenue at a glance." The agent then designs a Revenue tab and fills in the numbers every day. What the tab shows is not fixed. It can show this month's total in large type, bars per source, or both. The user decides the combination through conversation.

The app does not know what the agent does. The app only knows the list of parts and how to draw them. What revenue means and where it comes from is the agent's job. This is kyeot's principle "the app only provides generic parts for agents to use", applied to screens.

## Who does what

| Component | Responsibility | Does not know |
|---|---|---|
| App | The part list (catalog) and the code that draws each part. It receives a screen spec and draws the screen. It also has the screen where the user picks which tabs to show | What the data means or where it comes from |
| Deck server | Stores screen specs and data per user, keeps versions, and validates the format. Exposes the catalog to agents | The kind of agent |
| Agent | Finds out through conversation what screen the user wants, reads the catalog, writes the screen spec, and fetches data from external services | The app's internal code |
| Per-agent adapter | A thin layer that makes it easy for that agent to read the catalog and upload screen specs. For Hermes, it is one skill | Nothing. It is optional |

Users register their own server and agents, so the core of the product is the app's modular parts and the catalog. An adapter may or may not exist for a given agent. With the catalog alone, any agent can read the manual and write a screen spec.

## Parts

The catalog (`internal/uicatalog/catalog.json`) lists every part with its names, the values it accepts, their limits, and a short description. The server validates screen specs with it, and the app carries a copy of the same file. The catalog is the source of truth; the table below is an overview.

The parts below cover most screens made of numbers and lists, such as revenue, to-dos, habits, and workout logs.

| Part | Use | Accepts |
|---|---|---|
| `heading` | Section title | Text |
| `text` | Description text, a subset of Markdown | Text |
| `stat` | One large number with a change against a comparison | Label, value, unit, comparison value and its label, better direction. Both labels also take `{"$data"}` |
| `stats` | Two or three small numbers in one row. With `style: "tiles"`, each cell is a tile with a large number and a small unit | List of `stat` (each cell can set `decimals`, and `text` to show as is instead of value and unit) |
| `bars` | Vertical bars (trend by date). Optional period buttons (`ranges`) | List of labels and values. `pending` lists cell numbers not counted yet (hatched, no value; send 0 as the value). `mark` puts a dot on one cell, such as today; a period in `ranges` can have its own |
| `hbars` | Horizontal bars (comparison by source). `style: "stack"` stacks the shares in one bar with dot rows under it | List of names and values, optional `note` under a name. `showTotal` puts the total on top (off by default) |
| `line` | Line chart. Optional period buttons (`ranges`) with their own head and number cells, dashed reference lines (`guides`), and dots on a line (`marks`, filled or hollow) with a legend row (`markLegend`) | List of labels and values, multiple lines |
| `area` | Area (line chart with the area below filled). Takes the same `guides`, `marks` and `markLegend` as `line` | Same as `line` |
| `stackbars` | Stacked bars (total and breakdown per column; holding a column shows its parts). Optional period buttons (`ranges`) with their own head and number cells | Labels, series (name and list of values). `pending` lists cell numbers not counted yet |
| `groupbars` | Grouped bars (series side by side per column) | Same as `stackbars` |
| `spark` | A number with a small trend line | Label, value, unit, list of trend values |
| `donut` | Each item's share of the whole | List of names and values |
| `gauge` | Current value within a range (semicircle gauge) | Label, value, minimum, maximum |
| `heatmap` | Magnitude of cells on two axes, such as weekday × hour. `scale: "diverging"` colors gains and losses apart | Column names, rows (name, list of values, optional per-cell `entries`) |
| `calendar` | Values per date as calendar cell colors (contribution grid). Tapping or sliding over a cell shows that day's log | List of dates (`YYYY-MM-DD`), values, and optional `entries` `[{title, time, note}]`. `days` sets the period |
| `agenda` | Schedule. Folded: this week in one row with colored dots per kind, then rows by day from today. Tapping the month title or dragging the handle down shows the whole month and the picked day's rows. Tapping a row opens its `link`, or a sheet with when, where, status and note; a `todo` row's sheet has a "Done" button that sends it to the agent at once as a hidden task (with an undo) and a "Postpone" button that opens a draft about it. The month shows even with no data | `[{date, time, title, kind, source, note, done, link}]`: `date` `YYYY-MM-DD`, `time` shown as given (`15:00`, `Daily`; none means all day), `kind` `event`, `todo` or `routine` |
| `scatter` | Relation between two values | List of x, y, and names |
| `funnel` | Counts that shrink step by step, with conversion rates | List of step names and values |
| `treemap` | Shares of a whole as areas | List of names and values |
| `rank` | Top N items, largest first | List of names, values, and tags |
| `progress` | Progress toward a goal | Label, current value, goal value |
| `compare` | Two values side by side, with the difference | Two labels and two values |
| `countdown` | Time left until a set moment | Label, time (ISO 8601) |
| `list` | List of rows. `notes: true` makes it a notepad: the user writes, edits, deletes and sorts notes in it, your rows included, and the server saves that with no agent involved (`items` must be `{"$data": "bundle.list"}`, one per screen, not with `remove`). `valueSize: "big"` makes the right value 17px bold | Per row: title, secondary text, right-side value (`valueTone` ok, danger, sign), tag, `alert` line under the text, `reason` (why this row was picked, shown instead of the secondary text) |
| `table` | Table. `toneBySign`, `toneColumns` color + and - cells; `rowLinks` opens a screen or sheet per row | Column names and rows |
| `keyvalue` | Name and value pairs | List of names and values |
| `checklist` | Done and remaining items. If an item has `say`, the user can tap to check it | Title, whether done, message sent on check (`say`), message sent on uncheck (`undo`). Ticks arrive as a quiet `task.start` nobody sees; several ticks made within a few seconds come as one task, one line each. A reply is optional |
| `timeline` | Events in time order | Time, title, secondary text |
| `status` | OK, warning, or outage light per item | Name, status, note |
| `connections` | External services connected to the agent, their state, and one button per row | Name, status (connected, expired, error, off), account, button (message to send or https URL) |
| `badges` | Several short tags | Text and color |
| `callout` | Info, warning, error, or success box | Kind, title, text |
| `image` | One image | https URL, description, aspect ratio |
| `link` | A card that opens in the browser when tapped | Title, URL |
| `search` | Search box. Filters list parts on the same screen (`list`, `table`, `rank`, `badges`, `checklist`, `timeline`, `keyvalue`, `status`, `connections`) inside the app by the text the user types | Placeholder text, the `title` of the list to filter, field names to search |
| `pick` | Switches the same screen between several subjects (several apps, several accounts). Up to 5 draw as a segmented control, 6 or more as a chip row that scrolls sideways. A `$data` below it that points at the same bundle reads the picked choice's key of the same name first and falls back to the outer value. Keep the first choice's values at the outer keys so older apps and servers draw that one. One per screen | 2 to 20 `{key, label, ...values}`, `label` read aloud |
| `button` | Opens a draft of a fixed message to the agent when tapped (it goes only when the user sends it; `quiet` with an `undo` sends it as a hidden task at once and offers the undo, `quiet` without an `undo` asks first; a `refresh` button's `say` is the exception and goes at once; `sentText` replaces the "Sent to the agent" notice after a quiet send; `size: "small"` draws a small centered pill instead of a full-width button and `note` adds one small grey line under it, for a quiet entry such as a turn-on row; `chat: true` with only `say` opens the chat sheet tied to this tab instead of a new draft, sending nothing, only for an entry that changes the screen itself such as a new metric slot, never to add an item to a list; older apps open the `say` draft), or opens a detail screen (`open`) or sheet (`as: "sheet"`, `sheet`) | Label, message to send |
| `refresh` | Reloads this screen's numbers without leaving it: runs a routine (`routine`, no LLM cost) or sends `say` to the agent at once, and finishes when the `data` bundle arrives again. `bundles` (a list of bundle names) replaces `data` to fetch several sensor bundles again with one button. `style` is `button`, `icon` (round icon next to the update time) or `text` | `routine`, `say`, `data` (bundle to wait for) or `bundles`; at least one is required |
| `divider` | Divider line | None |
| `period` | Picks the costs period (day, week, month, or dates) and moves it back and forth. Every block on the same screen that reads `deck.costs.picked.*` follows it. With no costs yet it says why | None |
| `budget` | The monthly budget the user set and what is spent this month, over all agents | None |
| `rooms`, `routines` | The built-in Rooms and Routines screens, each as one whole part | None |
| `costs` | The old costs screen in one block. Kept for older apps; write the blocks it opens into instead | None |
| `use` | Calls a composite part (see below) | `part`, `with` |

Charts are drawn with the app's basic views only, without SVG. No native dependency was added, so the phone's development build does not need to be rebuilt.

Anything visible inside a part can be changed by the screen spec. Color is set with `color`. Theme-aware names (`accent`, `ok`, `warn`, `danger`, `neutral`, `blue`, `purple`, `teal`, `coral`, `green`, `yellow`) stay readable in both light and dark mode, and `#RRGGBB` is also accepted when needed. Elements that can be turned on and off, such as legends, axis ticks, percentages, and comparison text, are booleans starting with `show…`. Number precision is `decimals`, and ordering is `sort`. Inside list fields, each item can use `color`, `tags` next to the name, and `accent` in rank lists. With no options, a part is drawn as it looks today. The catalog is the source of truth for which options each part has.

When a screen spec is uploaded, the server matches names exactly, including case, and rejects unknown names and `null` values. Numbers must be in a range that fits their meaning: a number prop's `min`, `max`, and `integer` in the catalog give it (for example `decimals`, `limit`, `highlight`, `ratio`, `days`). Other numbers are limited to an absolute value of `limits.maxNumber`. Text lengths and list sizes of props are in the catalog too: a prop's `maxLength`, `minItems`, `maxItems`, and `limits.maxTextLength`, `limits.maxItems`. Limits on fields inside items (a period button's `label`, a `pick` choice's `label`) are not in the catalog yet; the description says them, and a rejection `reason` names them. The `url` of `image` and `link` accepts only `https://` addresses. Elements of list fields must be objects with only the names in the catalog's `fields`. Fields without `fields` (`labels`, `columns`, the table's `rows`) are text, numbers, or arrays of them.

Adding `link` to a part opens another deck screen when tapped. It points to a built-in screen (`costs`, `routines`, `rooms`, `approvals`) or a screen id of the same agent, as in `{"to": "costs", "period": "week"}`, and a small chevron appears at the end of the title. When each row must go somewhere different, such as list rows or rank rows, put `link` inside the row. The opening rules live in one place in the app (`app/src/ui/link.tsx`). If the target is in the tab bar, the app switches to that tab. If it is outside the tab bar or hidden, the app opens it as a screen. A built-in screen that does not exist yet opens briefly as a template, and "Add to tab bar" adds it. A missing agent screen shows "Screen not found" with a button that asks the agent to make it again.

A link can also open as a bottom sheet: `{"to": "<screen id>", "as": "sheet"}` draws that screen's blocks in a sheet, and `{"sheet": [blocks], "title": "…"}` draws blocks given inline (1 to 20). A row cannot open a web address directly: put a `link` block in a sheet, `{"sheet": [{"type": "link", "title": "Open the page", "url": "https://…"}]}`. A `button` does the same with `open` (a screen id, stacked), `open` plus `as: "sheet"`, or `sheet`; keep a `say` beside them and older apps, which do not know `open` or `sheet`, send that instead. Use a sheet for a short detail (a few numbers, one list) and a screen id for a long detail or one worth keeping. A sheet never opens another sheet: the deck rejects an inline sheet inside a sheet, and a screen link tapped inside a sheet closes the sheet and stacks the screen. Built-in screens always stack.

Any block takes `hideWhenEmpty: true` (catalog `common`): when its list or value is empty or its `$data` is not there yet, the whole block, title included, is left out instead of showing an empty note.

Any block also takes `hideWhenData: "<bundle name>"`: when that data bundle is present on the agent, the whole block is left out. Template "fill me in" buttons use it so they disappear once the data is uploaded.

Any block also takes `hideWhenFilled: "<bundle>.<key>"` (for example `reading.rules`): when the value at that path is filled (a list with at least one item, a non-empty text, a number, or `true`), the whole block is left out. Use it for an entry row that should go once the thing it turns on is on. `showWhenFilled: "<bundle>.<key>"` goes with `hideWhenEmpty`: when that path is filled, the block shows even with its own list empty and draws its `emptyText` instead (a results block right after turning something on). When the same screen has an entry block with `hideWhenFilled` on that path, the `showWhenFilled` block is left out while the path is empty, even with its own list filled, so the entry and the results never show together. Older apps ignore both (the entry row always shows, the results block hides when empty as before), and older servers drop them; servers that take them list `ui.hideWhenFilled` in Features.

`list` also takes `emptyTitleOnly: true` and `titleStatus`. With `emptyTitleOnly`, an empty list (no items, or `$data` not there yet) draws only its title row instead of the empty card (it needs `title` or `link`). `titleStatus` is short state text (one line, up to 20 characters) at the right of the title row, before the chevron (for example `Off`). While a quiet request from the sheet or screen that row opens is in flight, the row shows a spinner and "“<request>” in progress" in that place; the stop sits only in the sheet, under the request's button. Together they make a turn-on entry that is just a title row: `{"type": "list", "title": "Recommended", "items": [], "emptyTitleOnly": true, "titleStatus": "Off", "emptyText": "Auto picks are off", "link": {"to": "reading-auto", "as": "sheet"}, "hideWhenFilled": "reading.rules"}`. Older apps draw the `emptyText` card and no state text, and older servers drop both; servers that take them list `ui.titleStatus` in Features.

`list` takes `fold: "open"` or `"closed"`: a fold button appears on the title row, and pressing it leaves only the title and the row count. The value is the state before the first press; after that the phone remembers the user's choice per screen and title, also after the app restarts, so two lists with the same title on one screen share it. It needs a `title` and cannot be combined with `notes`. An empty list has nothing to fold, so it shows no button, and a search on the screen shows matching rows even when folded. Older apps always draw the rows. Older servers refuse a screen that has it; servers that take it list `ui.fold` in Features.

`spark`, `line` and `area` take `emptyText`: on `spark` it replaces "—" while `value` is null or not there yet, on `line` and `area` it replaces "No data yet" while no range has two numbers side by side to draw a line ("First value comes tomorrow" for a daily increase on its first day). `spark` `label` and `unit` also take `{$data}`, so a template can leave the slot names to the bundle and hide unused slots with `hideWhenEmpty`. Older apps show "—" and "No data yet" for `emptyText`, but draw a spark whose `label` or `unit` is `{$data}` as an "update the app" card (unused slots do not hide either); older servers drop `emptyText` and reject a `{$data}` label. When a slot name is fixed, write it as plain text in `label`. Servers that take them list `ui.chartEmptyText` in Features.

`line` and `area` take `floor` and `split`. `floor: "auto"` starts the y axis near the lowest value instead of 0, for values far from 0 that would otherwise draw almost flat (a balance between 40M and 48M); leave it out, or `"zero"`, to start at 0. `split: true` draws each line as its own small plot, one under another, each on its own axis with its name and value above it, for when one line is so much larger that the rest lie flat on the bottom; the legend is dropped and `guides` are not drawn. Older apps ignore both and draw one plot from 0, and older servers drop them; servers that take them list `ui.chartFloor` in Features.

A screen is placed in one of three spots: the tab bar, outside the tab bar, or hidden. The agent sets the spot with `place` when it uploads a screen. A detail screen reached only through a link from a summary screen is set to `hidden` to save tab slots. When the user tries to delete a screen that other screens link to, the confirmation dialog says which screens link to it.

The app's existing Rooms and Routines screens are also in the catalog as large parts (`rooms`, `routines`). They use data the deck already has and have their own behavior, so each is one whole part instead of being split into small parts. This way, built-in tabs and tabs made by agents are drawn the same way.

The Costs screen is made of ordinary blocks: `period`, `stat`, `stats`, `bars`, two `hbars`, and `budget`. The numbers come from `deck.costs.picked.*`, which the app computes for the period picked in `period`. Any of these blocks can be changed, moved, removed, or put on another tab. Screens saved earlier hold one block, `{"type": "costs"}`. The server keeps it as stored and sends it to the app that way, so older apps still draw it; newer apps draw the blocks listed for it in the catalog's `expands`. An agent always reads those blocks (`ui.list`, `ui.view`), can change one of them, and puts the whole screen back. A screen that would pass 60 blocks when opened stays as stored. Older apps show "update the app" in place of `period` and `budget`. Servers with this list `costs.blocks` in Features.

When the same layout repeats across several tabs, the agent can extract it into a composite part. A composite part is a named template that groups several basic parts. Upload it with `ui.part.put` as `{version, id, title, params, blocks}`, and put `{"$param": name}` in value slots. A screen calls it with one cell: `{"type": "use", "part": id, "with": {...}}`. When the server sends a screen to the app, it expands `use` into the part's blocks. The app never sees `use`, and older apps draw it as before. The agent's `ui.list` returns `use` as is.

A parameter's `kind` must match the kind of the property at its slot. Declared but unused parameters and `use` inside a part are rejected. In `with`, `required` values must be given. A missing optional value takes its `default`, and if there is none, the property is dropped. Values can also be `{"$data": ...}`. Uploading a new version of a part changes every screen that uses it, and the upload is rejected if any of those screens fails to expand with the new version. A part that screens use cannot be deleted. Limits are in the catalog's `parts` section: 20 per agent, 1–12 parameters, 1–20 blocks, and the expanded screen must also stay within the basic limits (60 blocks, 64 KB).

Agents get three guidelines. Extract a part only when the same layout repeats in two or more tabs. Put only values that differ per tab in parameters. Tell the user before changing a part, because every screen that uses it changes. In "Composite parts" at the bottom of Edit tabs, the user sees which tabs use each part. The detail screen shows a preview expanded with `sample` (`GET /api/agents/{id}/ui/parts/{pid}/preview`) and the change history. Only parts that no tab uses can be deleted there.

Parts follow the app's theme. Agents do not set fonts or sizes, and colors are theme names (or `#RRGGBB` when needed) set only where a part takes `color`. This way, every tab looks like part of the app no matter who made it, and light and dark mode and Korean and English fit automatically.

## Screen spec

A screen spec is JSON that describes one tab. It is the only thing the agent makes.

```json
{
  "version": 1,
  "id": "revenue",
  "title": "Revenue",
  "icon": "chart.line.uptrend.xyaxis",
  "blocks": [
    { "type": "bars", "unit": "KRW", "items": { "$data": "revenue.ranges.0.items" },
      "ranges": { "$data": "revenue.ranges" }, "range": "month" },
    { "type": "hbars", "title": "Where it came from", "unit": "KRW", "items": { "$data": "revenue.bySource" } },
    { "type": "button", "label": "Recalculate now", "say": "Recalculate the Revenue tab numbers now" }
  ]
}
```

The big number on top is the `head` of the picked period in the `revenue` bundle, whose shape is the Revenue row in "Templates" below.

A value slot can hold a number directly, or point to one field of a data bundle with `{ "$data": "…" }`. Keeping layout and numbers apart means the agent does not resend the screen spec when only the numbers change each morning.

`template` is optional. The app sets it to the id of the app template a screen came from, and uses it to show that template as added and to offer its newer versions, even after the screen is renamed or copied to another id. Agents need not send it: a put without `template` (or with `null`) keeps the one the screen had, in a chat edit's draft too. Servers without the `ui.template` feature refuse the key.

## Data

Data comes from three places.

The first is data bundles that the agent puts in. A bundle is one named JSON value (`revenue`), and the agent replaces it whole with results it fetched from external services and computed. All data that needs external credentials, such as App Store sales, ad revenue, or bank balances, comes this way. So the app and the deck server hold no credentials for external services. The agent's routines handle refreshes. When the user says "Refresh it every morning at 8," the agent creates a routine.

The second is data the deck already knows. Values on the deck server, such as costs, routines, and conversation counts, are referenced directly by names like `deck.costs.daily`. They are always up to date without the agent putting anything in.

The third is values written directly in the screen spec. Use them for values that rarely change, such as a target amount.

Each data bundle carries its update time. The app shows "Updated 3 hours ago" at the bottom of the tab and dims it when the data is too old.

## Tab layout

Each agent has its own tabs. When the user switches agents in the sidebar, the tab bar switches to that agent's tabs. An agent for work and an agent for personal tasks get different screens. Tabs are stored on the deck server, so picking the same agent on an iPhone or any other device shows the same tabs. So tabs do not show "who made it". An agent's tabs are made and edited by that agent.

The tab bar at the bottom shows Home plus up to `maxVisibleTabs` (4) of the agent's tabs. Home is always first and cannot be hidden. This prevents a badly made tab from making the app unusable. The user picks the other four from that agent's tabs. A newly registered agent starts with Home only and no template tabs. Tabs appear when the agent uploads a screen or the user adds a template.

The user picks them in "Edit tabs" in settings: turn tabs on and off and drag to reorder. Tabs not in the tab bar open from "Other screens" in the All tab or from "Not in tab bar" in Edit tabs. When an agent makes a new tab, it joins the tab bar only if a slot is free. If all slots are full, it goes outside the tab bar, and `ui.ack` reports this in `reason` with the current tabs. The agent can swap one out with `place=tab` and `replace=<tab id>`: the replaced screen moves outside the tab bar and is not deleted. An agent's `ui.layout` may reorder tabs or fill free slots but cannot drop a current tab. The agent passes the reason on to the user in conversation.

A tab icon is an SF Symbols name from the catalog `icons` list, which the app can draw on every platform; `iconHints` says what each one means. `icon` is optional: when it is empty or not in `icons`, the server picks one from the title and parts, saves it, and says so in `reason` of `ui.ack`.

The iOS system tab bar needs its tab slots declared in code ahead of time. So four slots for agent tabs are created ahead of time, and only the used ones are shown. Hiding or showing a slot redraws the tab bar and resets the state of the current screen (behavior documented in the expo-router type descriptions). This is accepted because tab layout does not change often.

## Templates

So users can add tabs without asking an agent, the app ships a few template tabs. A template is one screen spec. When the user picks a template in "Add tab" in Edit tabs, its screen spec is copied into the current agent's tabs. After copying, it is a normal tab, and the user can ask the agent to change it, for example "Add a progress bar for this month's budget to the Costs tab."

<!-- gen-template-docs:start (generated by scripts/gen-template-docs.mjs; do not edit by hand) -->
| Template | Contents | Data (bundle shape) |
|---|---|---|
| Rooms | Your rooms | Deck data. No bundle |
| Routines | This agent's routines | Deck data. No bundle |
| Costs | Agent costs | Deck data. No bundle |
| Today at a glance | Approvals, next routines, costs for the last 7 days | Deck data. No bundle |
| My computer | Network, disk, CPU and memory | The kyeot sensors upload `netwatch`, `disk`, `system`. The agent is not involved |
| Revenue | Revenue by period and where it came from | `revenue`: `ranges[{key,label,items[{label,value}],head{label,value,unit,change}}]`, `bySource[{label,value}]` |
| Habits | Streaks, today's check-ins, the last 14 days | `habits`: `streak`, `goals[{label,value,goal}]`, `today[{title,value,link{title,sheet[{type,items[{label,value}]}]}}]`, `days[{date,value,entries[{title,time,note}]}]` |
| To-dos | Open to-dos and today's deadlines | `todos`: `open`, `dueToday`, `items[{title,subtitle,value,link{title,sheet[{type,items[{label,value}],text,size}]}}]` |
| Notes | Links and text you saved | `memo`: `items[{title,subtitle,link{title,sheet[{type,title,subtitle,url}]}}]` |
| Workout | This week's sessions and time, recent workouts | `workout`: `week{count,minutes}`, `daily[{label,value}]`, `recent[{title,subtitle,value,link{title,sheet[{type,items[{label,value}]}]}}]` |
| Assets | Total over time and by asset | `assets`: `ranges[{key,label,labels[],series[{name,values[],color}],head{label,value,unit,change}}]`, `byKind[{label,value}]` |
| Stock trading bot | Market value, returns, today's fills | `stock`: `ranges[{key,label,labels[],series[{name,values[],color}],head{label,value,unit,change},stats[{label,value,unit}]}]`, `alerts[{label,state,note,link{title,sheet[{type,items[{label,value}],text,size}]}}]`, `strategies[[…]]`, `strategyDetails[{title,sheet[{type,items[{label,value}],text,size}]}]`, `holdings[{label,value,note,link{title,sheet[{type,items[{label,value}]}]},color}]`, `fills[{title,subtitle,value,link{title,sheet[{type,items[{label,value}],text,size}]}}]` |
| Crypto trading bot | Market value, returns, fills in the last 24 hours | `crypto`: `ranges[{key,label,labels[],series[{name,values[],color}],head{label,value,unit,change},stats[{label,value,unit}]}]`, `alerts[{label,state,note,link{title,sheet[{type,items[{label,value}],text,size}]}}]`, `strategies[[…]]`, `strategyDetails[{title,sheet[{type,items[{label,value}],text,size}]}]`, `prices[{title,subtitle,value,valueTone}]`, `zflow{labels[],series[{name,color,values[]}],guides[{value,label}],marks[{series,index,filled}]}`, `holdings[{label,value,note,link{title,sheet[{type,items[{label,value}]}]},color}]`, `fills[{title,subtitle,value,link{title,sheet[{type,items[{label,value}],text,size}]}}]` |
| My apps | New installs, release status, ratings and reviews | `apps`: `ranges[{key,label,labels[],series[{name,values[],color}],head{label,value,unit,change}}]`, `totals{installs,updates,revenue}`, `releases[{title,subtitle,tags[{label,color}],link{title,sheet[{type,label,value,goal,showPercent,showValue,items[{label,value}]}]}}]`, `rating{average,prev}`, `recentReviews[{title,subtitle,value,link{title,sheet[{type,items[{label,value}],text,size}]}}]`, `countries[{label,value,color}]`, `funnel[{label,value}]`, `list[{key,label,ranges[{key,label,labels[],series[{name,values[],color}],head{label,value,unit,change}}],totals{installs,updates,revenue},releases[{title,subtitle,tags[{label,color}],link{title,sheet[{type,label,value,goal,showPercent,showValue,items[{label,value}]}]}}],rating{average,prev},recentReviews[{title,subtitle,value,link{title,sheet[{type,items[{label,value}],text,size}]}}],countries[{label,value,color}],funnel[{label,value}]}]`, `reviews[{title,subtitle,value,link{title,sheet[{type,items[{label,value}],text,size}]}}]` |
| Service status | Response per address, incidents, certificate expiry | `uptime`: `services[{label,state,color,note,link{title,sheet[{type,items[{label,value}],title,unit,style,showPercent}]}}]`, `up`, `uptime7d`, `avgMs`, `incidents[]`, `ranges[{key,label,labels[],series[{name,values[],color}],head{label,value,unit,change}}]`, `jobs[{label,state,color,note}]`, `certs[{label,state,color,note}]` |
| Reading | Picks by topic, saved articles, summaries | `reading`: `picks[]`, `saved[{title,subtitle,link{title,sheet[{type,text,title,subtitle,url,label,say,quiet,kind,undo}]}}]`, `read[{title,subtitle,link{title,sheet[{type,text,title,subtitle,url}]}}]`, `archive[{title,subtitle,link{title,sheet[{type,text,title,subtitle,url}]}}]`, `rules[]`, `topics[{key,label,picks[],saved[{title,subtitle,link{title,sheet[{type,text,title,subtitle,url,label,say,quiet,kind,undo}]}}],read[{title,subtitle,link{title,sheet[{type,text,title,subtitle,url}]}}],archive[{title,subtitle,link{title,sheet[{type,text,title,subtitle,url}]}}]}]` |
| Schedule | This week's calendar, events and to-dos by date | `schedule`: `items[{date,time,title,kind,source,done,note}]` |
| Metric tracker | Metric numbers, what to check, the trend | `metrics`: `cards[{label,unit,value,values[]}]`, `totals[{label,value,unit}]`, `trend[{key,label,labels[],series[{name,values[]}]}]`, `source[{label,value}]` |
| Project | Milestone progress and this week's tasks | `project`: `milestones[{label,value,goal}]`, `week[[…]]` |
<!-- gen-template-docs:end -->

The `reading` template starts with auto picks off, so its example has empty `picks`. Once turned on, a `picks` row is `{title, subtitle (topic, source), reason (why it was picked), link{title, sheet[...]}}`; the turn-on and turn-off messages from the app say what to change. The user saves a pick in the app without you: the server moves the row from `picks` to `saved`, so read the bundle again right before you put new picks, and leave out rows already in `saved`, `read`, or `archive`. Whether auto picks are on is `rules` alone: filled `rules` hides the turn-on row and keeps the "Recommended" block on screen even with no `picks` yet; empty `rules` brings the row back. Older bundles may still have an `auto` list; nothing reads it.

Rooms, Routines, Costs, and Today at a glance use only deck data, so numbers appear as soon as they are picked. My computer needs no setup either, because kyeot's sensors upload its three bundles. Network is measured every 20 seconds and `netwatch` is uploaded every 5 minutes (immediately when the status changes). `disk` is uploaded every 10 minutes. CPU, memory, swap, and battery are uploaded every 30 seconds as `system`. The `status` of `system` is warn for CPU at 85% or more and memory at 90% or more, warn for battery at 20% or less, danger at 10% or less, and off when there is no battery. The server measures each bundle separately, and only the app template combines them into one screen. Turn sensors off with `KYEOT_SENSORS=off`. The rest are contract templates. They are empty frames with only a layout, and the "Ask the agent to fill this in" button in the tab sends a request that includes the bundle name and example shape from the table. When the agent uploads a bundle, the server checks it against the `$data` paths of the screen specs that use it. If a path is missing, a number slot holds a non-number, or a list field has a key not in the catalog's `fields`, the server still saves the bundle and reports it in `reason` of `ui.ack`. The table is generated from the app's `app/src/ui/templates.ts` by `node scripts/gen-template-docs.mjs`.

## How agents learn and upload

The deck server serves the whole catalog at `GET /ui/catalog`, without authentication. It contains the part list with each part's props and limits, the size and count limits (`limits`), theme colors, tab icons, link targets, composite part limits (`parts`), and the deck values (`deckData`). It holds no example screens; the examples are in this document and in `docs/connect-your-agent.md`.

The agent uploads screen specs and data bundles with the protocol messages `ui.put` and `data.put`. The deck server validates each screen spec against the catalog. It rejects unknown parts and oversized screen specs with a reason, and the agent reads the reason, fixes the spec, and uploads it again.

For agents that do not speak the deck protocol directly, such as Hermes, the bridge does it for them. The bridge opens a small address reachable only inside the Mac. The agent sends screen specs there, and the bridge forwards them to the deck server. Hermes gets one skill (`deck-ui`) that is the start page written for this address. The skill is embedded in the executable. When the bridge opens the screen address and connects, it installs the skill into the Hermes folder. If the installed file's content differs, it keeps the old file as `SKILL.md.bak-<time>` (the newest three are kept) and replaces it; a linked file or folder is left alone. Even without the skill, an agent that knows the guide address can do the same.

The deck server also serves the instructions themselves, as small markdown pages, at `GET /guide`, without authentication and under the same conditions as the catalog. `GET /guide` is the start page: a table from what the user wants to the one page for that job. `GET /guide/<page>` is one job, `GET /guide/component/<name>` is one component with its properties and limits, written from the catalog, and `GET /guide/template/<id>` is one template with the bundle that fills it. Pages write each action as the websocket message to send. An agent reads the start page and then only the page for the job at hand, so it does not need the whole catalog in its context. When the server rejects or warns about an upload, the `ui.ack` carries a `guide` field next to `reason` with the name of the page that explains it, for example `data` or `component/bars`; read it at `GET /guide/<that value>`. `kyeot guide [page]` prints the same pages without a running server. The Hermes bridge serves the same paths on its local address with each action written as a command for that address; those pages come from the bridge's own executable, never from the server.

## Safety

Agents send only screen specs. The app draws only parts in the catalog, so an agent has no way to run code inside the app. The deck server stores screen specs and data per owner, and an agent can change only its own owner's tabs. Screen spec size and data bundle size are limited.

The user can move a list row between sibling lists of a bundle, or drop it, without the agent (for example, marking a saved article as read). The server keeps these marks beside the bundle and lays them over it every time it hands the bundle out, to the app and to the agent's `ui.list`. The agent sees the moved row where the user put it, and a later `data.put` keeps the move. If that `data.put` was built from a copy read before the move and leaves the row out (for example, it replaced the picks), the server keeps the row where the user moved it and says so in the `reason` of `ui.ack`. A row the user dropped that a later `data.put` brings back counts as saved again and shows; a mark whose row is no longer in the bundle goes. A row is known by the address it opens, or by its title when it opens none.

Every change to a screen spec keeps a version. When the user says "Change it back to how it looked yesterday," the agent uploads the previous version again. The user can also pick a previous version in Edit tabs in settings.
