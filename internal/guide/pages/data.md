# Data bundles: upload, change, and point at values

Use this page when: only the numbers or rows of a tab change ("recalculate", "the numbers are wrong", "why is this tab empty"), or you need to know how a spec reads a bundle.
Not for: changing blocks → guide/edit-screen; a note the user asked you to write down → guide/notes; a daily update → guide/schedule; deleting a bundle → guide/remove.

## Steps
1. **Read what is there.**
   ```call ui.list
   ```
   Check: you found the bundle under `data.<name>.value` and the paths the screen's blocks read (each `{ "$data": "<bundle>.<path>" }` in `screens[].spec`).
2. **Build the whole new value.** Start from the copy you read, change the part that changed, keep every other key.
   Check: every path the spec reads exists in your value, numbers where a number is read, arrays where a list is read.
3. **Upload the whole bundle.**
   ```call data.put name=revenue
   { "ranges": [
       { "key": "day", "label": "Day", "items": [ { "label": "11/10", "value": 51000 }, { "label": "11/11", "value": 38000 } ],
         "head": { "label": "Yesterday", "value": 38000, "unit": "KRW", "change": "-13,000 25%" } },
       { "key": "month", "label": "Month", "items": [ { "label": "Oct", "value": 950000 }, { "label": "Nov", "value": 1200000 } ],
         "head": { "label": "This month", "value": 1200000, "unit": "KRW", "change": "+250,000 26%" } } ],
     "bySource": [ { "label": "App Store", "value": 800000 }, { "label": "Ads", "value": 400000 } ] }
   ```
   Visible strings in examples are English samples: write them in the user's language.
   Check: the ack is ok. If its `reason` lists paths that do not match the screen, fix the value and upload again.
4. **Tell the user in one line what changed.**

## Reference
A `$data` value is a dot-separated path. The first segment is the bundle name, the rest are keys inside it. A numeric segment picks an array element.

| Path | Value in the bundle of step 3 |
|---|---|
| `revenue.ranges.1.head.value` | `1200000` (index 1 is the month range here; the index follows the order of your own `ranges` → guide/charts) |
| `revenue.ranges.0.items` | The day bars, an array (an `items` slot) |
| `revenue.bySource.0.value` | `800000` |

A wrong path is not rejected: the app draws "—" or a "no data yet" message.

Paths starting with `deck.` are values the deck already knows; the app computes them and nothing is uploaded. The table is the whole list.

| Path | Slot | Meaning |
|---|---|---|
| `deck.costs.today` | number | Your cost today (USD) |
| `deck.costs.week` | number | Cost over the last 7 days |
| `deck.costs.month` | number | Cost this month |
| `deck.costs.daily` | items | Cost per day over the last 7 days |
| `deck.costs.picked.*` | 15 values | Costs of the period the user picked → guide/component/period |
| `deck.approvals.count` | number | Requests waiting for the user's approval |
| `deck.tasks.today` | number | Conversations started today |
| `deck.routines.upcoming` | items | Up to 5 routines due next |

The `ui.list` answer:

| Key | Holds |
|---|---|
| `screens` | `[{ "id", "version", "spec" }]` |
| `tabs` | Screen ids in the tab bar, in order → guide/place |
| `data` | `{ "<name>": { "value", "updatedAt" } }`, your bundles |
| `parts` | Composite parts → guide/parts |
| `hidden` | Screens the user hid everywhere (read-only) |
| `locked` | Screens the user locked against deletion (read-only) → guide/remove |
| `order`, `pinned` | Order of screens outside the tabs, and those drawn first (read-only) → guide/place |
| `pickHidden` | `pick` choices the user hid (read-only) |

## Rules
| Rule | Why |
|---|---|
| Always send the whole bundle; to change part of it, read it, edit the copy, and send all of it back | `data.put` replaces the whole value. There is no partial update, and bundles have no versions |
| Put changing numbers in a bundle and point to them with `$data`. Write a number in the spec only if it is shown once | A number written into the spec never changes |
| Point number slots at numbers and list slots at arrays; item fields follow the component → guide/components | A mismatch draws "—" instead of the value |
| After uploading, compare `data` in `ui.list` with the spec's paths once | A wrong path is accepted silently |
| Bundle name: lowercase letters, digits, `-`, up to 32 characters, usually the screen id. `deck` is not allowed | `deck.` paths belong to the deck's own values |
| The value is one JSON object, up to 256KB; up to 20 bundles per agent | The deck rejects more |
| For what the deck already knows (costs, routines, approvals), use `deck.` paths and make no bundle | The app keeps those current by itself |
| Read the user's settings keys; do not try to set them | They are the user's choices in the app → guide/place |
| Do not write a note into a notes list's bundle → guide/notes | The upload replaces the list |
| When the `reason` starts "kept with the preview of the screen", do not say the numbers changed | The bundle waits with that preview and is live only once the user adds or saves it → guide/check-screen |

## Next
| If | Read |
|---|---|
| The ack has a `reason` you cannot place, or a rejection | → guide/replies |
| The tab came from a template and you need its bundle shape | → guide/templates |
| The numbers should update every day | → guide/schedule |
| The screen needs a way to reload on a tap | → guide/refresh |
| A part can be empty | → guide/empty |
