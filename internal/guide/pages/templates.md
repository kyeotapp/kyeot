# Templates: place one, fill one

Use this page when: a ready-made screen covers the request, or the user added a template tab in the app and asks you to "fill it in".
Not for: a screen no template covers → guide/new-screen; a message from a button on a template tab → guide/from-the-app.

## Reference

| Template id | Screen | Who fills it |
|---|---|---|
| `rooms`, `routines`, `costs`, `today` | Rooms, Routines, Costs, Today at a glance | the deck; nothing to upload |
| `computer` | My computer: network, disk, CPU, memory, battery | Kyeot's sensors |
| `revenue` | Revenue | you, bundle `revenue` |
| `habits` | Habits | you, bundle `habits` |
| `todos` | To-dos | you, bundle `todos` |
| `workout` | Workout | you, bundle `workout` |
| `assets` | Assets | you, bundle `assets` |
| `stock-bot` | Stock trading bot | you, bundle `stock` |
| `crypto-bot` | Crypto trading bot | you, bundle `crypto` |
| `my-apps` | My apps | you, bundle `apps` |
| `service-status` | Service status | you, bundle `uptime` |
| `reading` | Reading | you, bundle `reading` |
| `schedule` | Schedule | you, bundle `schedule` |
| `tracker` | Metric tracker | you, bundle `metrics` |
| `project` | Project | you, bundle `project` |

Each template has a card with the exact bundle shape and the rules of that template only: → guide/template/revenue.

## Steps

To place a template, do steps 1 to 4. When the tab is already there and the user says "fill it in", do steps 3 and 4.

1. **Read what exists.**
   ```call ui.list
   ```
   Check: you know whether that template is already a screen and how many of the 4 tab slots are used.
2. **Place it.** Add `lang=en` when the user writes in English.
   ```call ui.template id=computer place=tab
   ```
   `place` is `tab` (the default for a new screen), `off`, or `hidden`. When the tab bar is full the screen goes outside it and `reason` says so; to swap a tab out with `replace=<tab id>`, read → guide/place.
   Check: the reply is `ok`. Its `id` is the screen id: a copy such as `computer-2` when that id already held another screen. A template already added is not saved again, only moved by `place` → guide/place. If it is rejected, tell the user the `reason`. In a conversation a newly placed template is kept as a preview (`reason` starts "kept as a preview") and `replace` is not done: check it → guide/check-screen before you tell the user, and do not say the tab was added.
3. **Read the template's card**, such as → guide/template/todos. A template filled by the deck or by sensors needs no bundle: skip step 4.
   Check: you have the bundle name and every key of its shape.
4. **Upload the bundle** with exactly the names and shapes on the card. The request text from the app carries the same shape.
   ```call data.put name=todos
   { "open": 2, "dueToday": 1, "items": [
     { "title": "Send the invoice", "subtitle": "Due today", "value": "Today" },
     { "title": "Book the dentist", "subtitle": "This week" } ] }
   ```
   Visible strings in examples are English samples: write them in the user's language.
   Check: the reply is `ok` and you read its `reason`. If a key name differs, that slot stays empty and `reason` tells you which path is off: fix it and upload again → guide/replies.

## Rules

| Rule | Why |
|---|---|
| When a template covers the request, place it yourself. Do not build a copy, and do not send the user to settings | The call adds it the way the app's template list does, so the user has nothing to do in settings |
| When you fill a template tab, do not touch its spec. Change the spec only when the user asks to change how the tab looks → guide/edit-screen | Filling needs only the bundle. A template tab the user wants changed is a screen like any other, and a new template version keeps their changes |
| No template lets the user tick or type on the screen. When they must, build the screen instead → guide/new-screen | `habits` and `todos` only show rows you upload |
| Change any block of a placed `costs` tab like those of your own screens → guide/edit-screen | It is ordinary blocks reading the deck's values |
| Do not build the My computer tab yourself. Place `computer` | Kyeot measures that computer itself |
| Do not `data.put` under `netwatch`, `disk`, or `system`, and do not create monitoring scripts or routines for them | Kyeot's sensors upload those bundles |
| Use the bundle name and key names from the card exactly | A slot whose key name differs stays empty |

## Next

| If | Read |
|---|---|
| The tab bar is full and the user wants the template in it | → guide/place |
| The bundle should be computed again every day | → guide/schedule |
| You change one part of a bundle that already has data | → guide/data |
| No template covers the request | → guide/new-screen |
