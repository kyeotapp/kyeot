# Where a screen sits: tab bar, outside the tabs, hidden

Use this page when: the user asks to reorder tabs, move a screen into or out of the tab bar, or hide a screen, or a reply says the tab bar is full.
Not for: building the screen → guide/new-screen; deleting a screen → guide/remove; what a tap opens → guide/links.

## Reference

| Place | `place` | Where the user finds it |
|---|---|---|
| Tab bar | `tab` | The bottom tab bar. Home holds the first slot and is separate; you control up to 4 slots |
| Outside the tabs | `off` | "Other screens" in the All tab, "Outside tabs" in tab editing |
| Hidden | `hidden` | Shown nowhere. Opened only by a link on another screen |

A new screen uploaded without `place` joins the end of the tab bar when a slot is free. When the slots are full it goes outside the tabs, and the reply's `reason` says so and lists the current tabs (it starts 「탭이 다 차서 탭 밖에 두었다」). A screen that exists keeps its place when it is uploaded again without `place`.

The answer to `ui.list` also carries what the user set in the app:

| Key | Meaning |
|---|---|
| `tabs` | Screen ids in the tab bar, in order |
| `hidden` | Screens hidden everywhere |
| `order` | Order of the screens outside the tabs |
| `pinned` | Screens outside the tabs that are drawn first |
| `locked` | Screens the user locked against deletion → guide/remove |
| `pickHidden` | `pick` choices the user hid |

## Steps

1. **Read the current state.**
   ```call ui.list
   ```
   Check: you know the ids in `tabs`, how many of the 4 slots are taken, and the id of the screen to move. Take ids from this answer, not from a title or a template name: a template copy may be `computer-2`.
2. **To reorder tabs, or to put a screen that sits outside the tabs into a free slot, send the new tab order.** List every current tab and use only ids from step 1. "First" or "top" means the first id in the array, the slot right after Home; Home itself does not move.
   ```call ui.layout
   ["revenue", "workout"]
   ```
   Check: the reply is ok. A list that leaves out a current tab is rejected.
3. **To move a screen to another place, upload it again with `place`.** Send the saved spec from step 1 (`screens[].spec`) unchanged. A template tab is moved with `ui.template` and the same `place` → guide/templates. In a conversation this does not move a saved screen: the upload is kept as a preview and `reason` says "place was not used: the screen stays where it is". Then use `ui.layout` (step 2) to put it in a free tab slot, or tell the user to move it in tab editing.
   ```call ui.put place=hidden
   <the saved spec of that screen>
   ```
   Check: the reply is ok. If it has a `reason`, read it: it says when the screen was placed somewhere else.
4. **If the `reason` says the tab bar is full and the user asked for the tab bar, swap one tab out.** Pick the tab the user named, or ask which one. Then upload again with `replace`. In a conversation `replace` is not done (`reason`: "replace was not done: a preview takes no tab away"): tell the user which tab you would drop and let them swap it in tab editing.
   ```call ui.put place=tab replace=workout
   <the saved spec of that screen>
   ```
   Check: the `reason` says which tab moved outside the tabs.
5. **Tell the user where the screen is now.** If `reason` says "was not used" or "was not done", nothing moved: say that, not a new place. If the screen went outside the tabs, pass the `reason` on as is. If a tab was swapped out, say which tab moved and that they can put it back in tab editing.

## Rules

| Rule | Why |
|---|---|
| Never use `ui.layout` to make room. It only reorders tabs or fills free slots | A list that drops a current tab is rejected; an agent cannot take a tab out this way |
| Put only screen ids that exist now in `ui.layout`, not template ids such as `rooms` | A template id exists only if the user added that template. A new agent has none |
| Send at least one id in `ui.layout` | An empty list is rejected |
| A preview is not put on the tab bar by `ui.layout` or `place=tab`. The person adds it from the preview → guide/check-screen | The deck refuses: the `reason` says "is a preview the person has not added yet" |
| Use `replace` only together with `place=tab` | Any other combination is rejected |
| Do not try to set `hidden`, `order`, `pinned`, `locked`, or `pickHidden`. Read them only | The user set them in the app; they are the user's choices. What `locked` stops → guide/remove |
| Tell the user which tab was replaced. The replaced screen is not deleted | It moves outside the tabs, and the user must know where to find it |
| Upload a detail screen that is reached from a summary screen with `place=hidden`, and point to it with a `link` → guide/links | It opens from the link and does not use a tab slot |
| If the user wants a hidden screen in the tab bar too, upload it again with `place=tab` (outside a conversation; in one, see step 3); the same content is fine | `place=tab` moves it and takes it off the hidden list |

## Next

| If | Read |
|---|---|
| A summary screen should open the hidden screen | → guide/links |
| The user wants the screen gone, not moved | → guide/remove |
| The screen does not exist yet | → guide/new-screen |
| The reply was rejected and the `reason` is unclear | → guide/replies |
