# Going back to an earlier version

Use this page when: the user asks to undo a change to a screen or to go back ("previous version", "two versions back", "the one from this morning"), or to bring back a removed screen.
Not for: changing a screen to something new → guide/edit-screen; wrong or old numbers → guide/data.

## Steps

1. **List the saved versions of the screen.** They come newest first, each with `version`, `createdAt` (milliseconds), `current`, and `summary`.
   ```call ui.versions id=habits
   ```
   Check: you see the entry with `current: true`. That is what the user sees now.
2. **Pick the version the user means.** "Previous" is the entry right after the current one, "two back" the one after that. Match a time with `createdAt` and a description with `summary`.
   Check: you have one version number. If the version asked for is not in the list, tell the user that only the latest 20 versions can be restored, and stop.
3. **Revert to that version number.**
   ```call ui.revert id=habits to=3
   ```
   Check: the reply is ok. A `reason` that starts "restored version 3 as version …" means it is live as that new version. A `reason` that starts "version 3 is restored in the draft only, no new version yet" means the saved screen is unchanged: the restored version waits as a preview or in the user's open edit, and the rest of the `reason` says which.
4. **Tell the user in one line.** Live: which version is back. In the draft only: the earlier version is ready to look at, and it is back once they save or add it → guide/check-screen. Also say that the numbers did not change: bundles have no versions.

## Rules

| Rule | Why |
|---|---|
| Never rebuild the old spec from memory or from earlier messages. Use `ui.versions` and `ui.revert` | A new conversation does not have those messages, and a rebuilt spec drifts from what was saved |
| Restore only from the latest 20 versions; if the one asked for is older, say so | The deck keeps only those for restoring |
| To undo a revert, revert again the same way | A live revert uploads the old version again as a new version, so it is itself a version |
| For a removed screen, use the same steps with its id | A removed screen keeps its versions |
| Do not promise that a revert brings old numbers back | Bundles have no versions; reverting a screen does not change its data |

## Next

| If | Read |
|---|---|
| The numbers also need to go back or be recomputed | → guide/data |
| The restored screen should sit in another place | → guide/place |
| The user wants a further change after the revert | → guide/edit-screen |
| The reply was rejected and the `reason` is unclear | → guide/replies |
