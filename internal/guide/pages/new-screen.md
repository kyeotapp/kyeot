# Build a new tab

Use this page when: the user asks for a tab, screen, or dashboard that does not exist yet.
Not for: changing a screen that exists → guide/edit-screen; "fill it in" on a template tab → guide/templates; a tab that keeps notes or links → guide/notes.

A screen is one spec (JSON). Numbers that change stay out of it: they go in a data bundle, and the spec holds a placeholder such as `{ "$data": "todos.open" }`.

## Steps

1. **Read what exists.**
   ```call ui.list
   ```
   Check: you know whether your id is taken and how many of the 4 tab slots are used.
2. **Look for a template.** The ids: `rooms`, `routines`, `costs`, `today`, `computer`, `revenue`, `habits`, `todos`, `workout`, `assets`, `stock-bot`, `crypto-bot`, `my-apps`, `service-status`, `reading`, `schedule`, `tracker`, `project`. If one covers the request (`computer` for disk, CPU, and memory), place it instead of building one → guide/templates. No template lets the user tick or type: for ticks (habits, to-dos to check off) build the screen with a `checklist` (step 4), not `habits` or `todos`. `reading` recommends articles; a tab where the user saves links → guide/notes.
3. **Ask what they want to see** (one big number, bars by date, a comparison by source, or just a list) **and where the content comes from** (you compute it, a routine does, or the user enters it). Skip what they already said.
4. **Pick the components.** Read the list → guide/components, then the card of each one you use, such as → guide/component/list. Names and properties from memory get rejected.
   Check: a component does each thing the user must be able to do on the screen (type, tick, delete, open a web page). If one is missing, read → guide/no-fit before you write a spec. Something the user did not ask for is no reason to stop: leave it out.
5. **Write the spec.** Changing numbers go in a bundle; for paths and for values the deck already knows (`deck.` paths), read → guide/data. A screen whose bundle you or a routine can compute again gets one refresh block → guide/refresh. A list only the user fills (saved links, to-dos they tell you) gets none. Before you upload, go down the rules on → guide/design-rules.
6. **Compute the numbers. Upload the bundle first, then the spec.** One big number on top, then the list behind it; for just a list, leave the `stat` out.
   ```call data.put name=todos
   { "open": 2, "dueToday": 1, "items": [
     { "title": "Send the invoice", "subtitle": "Due today", "value": "Today" },
     { "title": "Book the dentist", "subtitle": "This week" } ] }
   ```
   Visible strings in examples are English samples: write them in the user's language.
   ```call ui.put
   { "version": 1, "id": "todos", "title": "To-dos", "icon": "checklist",
     "blocks": [
       { "type": "stat", "label": "Open", "value": { "$data": "todos.open" } },
       { "type": "list", "title": "Open to-dos", "items": { "$data": "todos.items" }, "emptyText": "Nothing left for today" } ] }
   ```
   Check: both replies are `ok`, and you read `reason` in both. What a `reason` asks for, and a rejection (`blocks[2]: ...` names the block) → guide/replies.
7. **Read where it went.** A `reason` that starts "kept as a preview, not on the tab bar and not saved yet": the user adds the screen themselves. Read → guide/check-screen now and make its call before you say anything. Without that phrase the screen is live and `reason` says where it sits (to move it → guide/place).
8. **Tell the user** what → guide/check-screen says to say. For a preview, never say the tab was added. Ask when to recompute the numbers: just now, or daily. Daily: read → guide/schedule.

## Rules

| Rule | Why |
|---|---|
| Bundle before spec | In the other order the screen briefly shows "—" |
| `id`: lowercase letters, digits, `-`; starts with a letter or digit; up to 32 characters | The deck rejects other ids. An upload with an existing id becomes a new version of that screen |
| `version` is always `1` | It is the spec format; the deck counts your revisions itself |
| `title`: 1–20 characters as the user sees them (an emoji counts as one), in the user's language. Keep it to 15 or fewer | The app cuts longer titles |
| `icon` is optional; the names are on → guide/icons. Never invent a `template` key | With no icon, or one the catalog does not have, the server picks one from the title and components and says so in `reason`. `template` is set by the app |
| `blocks`: 1–60, only components and properties from the cards. One spec up to 64KB, 20 screens per agent | The deck rejects anything else |
| Order top to bottom: the summary number (`stat`, `stats`, or a chart whose `head` shows it), then the trend or breakdown, then the detail list. A plain list the user asked for needs no summary number | The user reads the answer first and the reasons after |
| Build the blocks the user asked for. Add no count, search box, button, or section on your own (the refresh from step 5 is the exception); offer it in a sentence | The user reads extra controls as clutter |

## Next

| If | Read |
|---|---|
| The request truly splits (a list or a calendar) and you cannot decide | → guide/options. Otherwise build one finished screen |
| You are not sure what a button tap does | → guide/actions |
| Day, week, and month buttons on a chart; negative values | → guide/charts |
| A block that hides when empty, or placeholder text | → guide/empty |
| A tap that opens another screen, a sheet, or a web page | → guide/links |
| The same group of blocks on two or more tabs | → guide/parts |
