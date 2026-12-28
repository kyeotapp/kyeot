# Removing a screen, a bundle, or a composite part

Use this page when: the user asks to delete a screen, a data bundle, or a composite part.
Not for: taking a screen out of the tab bar or hiding it → guide/place; undoing a change → guide/versions; emptying a list inside a bundle → guide/data.

## Steps

1. **Read the current state.**
   ```call ui.list
   ```
   Check: the thing to remove is there (`screens`, `data`, or `parts`). For a screen, its id is not in `locked`. If it is locked, tell the user that they locked this screen in the app and that it stays, and stop.
2. **Ask the user to confirm, naming exactly what will go** (the confirm rule is in → guide/start). This also covers the template tabs (`rooms`, `routines`, `costs`). To drop one block of `costs`, edit the screen → guide/edit-screen.
   Check: the user said yes.
3. **Before removing a screen, fix the links that point to it.** Look through the spec of every other screen from step 1 for a `link` whose `to` is this screen id. Change or take out each one and upload that screen again → guide/links.
   Check: no other screen links to the id.
4. **Remove it.** One call per thing.
   A screen:
   ```call ui.remove id=cost-detail
   ```
   A bundle:
   ```call data.remove name=revenue
   ```
   A composite part (→ guide/parts):
   ```call ui.part.remove id=money-card
   ```
   Check: the reply is ok. A part is rejected while a screen still uses it (「쓰는 화면이 있어 지울 수 없다」 and the screen ids): take the `use` block out of those screens, or remove those screens, then send it again.
5. **Tell the user in one line what was removed.** Removing a screen leaves its bundle in place; say so, and remove the bundle only if the user wants that too.

## Rules

| Rule | Why |
|---|---|
| Do not remove a screen listed in `locked` | The user locked it against deletion; the deck rejects it (its `reason` starts "the person locked the screen"), and trying again does not help |
| Ask the user before every removal → guide/start | A removed tab disappears from the user's phone, and a bundle has no undo |
| Fix the links on other screens before you remove a screen | A link to a removed screen stops opening anything |
| Remove a composite part (→ guide/parts) only after no screen uses it | The deck rejects it while a screen uses it |
| If the user only wants the tab out of the way, move it instead → guide/place | A screen outside the tabs or hidden keeps its content |

## Next

| If | Read |
|---|---|
| The user wants a removed screen back (it keeps its versions) | → guide/versions |
| A screen should leave the tab bar but stay | → guide/place |
| A link on another screen needs changing | → guide/links |
| The reply was rejected and the `reason` is unclear | → guide/replies |
