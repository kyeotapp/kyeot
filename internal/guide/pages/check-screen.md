# Check a screen before the user sees it

Use this page when: you uploaded a new or changed screen in a conversation and have not told the user yet.
Not for: a rejected upload → guide/replies; writing the spec → guide/new-screen, → guide/edit-screen; only numbers changed → guide/data.

A screen uploaded in a conversation is kept as a preview. The report is `{id, title, state, checks, blocks}`; `state` is `preview` or `saved`. Each check has `check`, `result`, `at` (the place), `text`, and `note`. Every check name appears at least once. The deck reads the screen with the data in the bundles now: `ok` says nothing about more rows or longer text later.

Reading this page checks nothing: make the call in step 1.

## Steps

1. **Ask for the report.**
   ```call ui.view id=<screen id>
   ```
   Check: the reply is `ok` and has `checks`. If not, tell the user the screen could not be checked, and stop.
2. **Read `blocks` top to bottom.** `shows` is the text the user reads, `rows` the row count, `empty` the text shown with no rows; `hidden: true` is a block not drawn now, and nothing in it was checked. Each `press` says what a tap on `on` does: `does` is `screen`, `sheet`, `url`, `chat`, `send`, `run`, `input`, or `nothing`, and `then` says it in words → guide/actions.
   Check: a button never has `input`. A label that promises to add or write needs a `list` with `notes: true` (`input`) → guide/notes, or a quiet button (`send`); with `chat` or `nothing` it imitates an input → guide/no-fit, → guide/actions.
3. **Go through `checks` from top to bottom.** Skip none.
   - `ok`: nothing to do.
   - `fix`: wrong as it is. Read the page the Reference table names, then change the place in `at`.
   - `look`: may be meant. Keep it when the user asked for exactly that; otherwise fix it the same way, once.
   - `unknown`: change nothing. Keep its name and `note` for step 6.
4. **Upload all fixes in one upload, then do step 1 again.** Nothing to fix: go to step 6.
   ```call ui.put
   <the whole screen spec with the fixes, same id>
   ```
   A fix in the data goes up as the whole bundle → guide/data.
   Check: the reply is `ok`, and you read its `reason`.
5. **Count.** The same `check` at the same `at` is `fix` for the third time: stop fixing, tell the user its `note`, and ask what they want. A `look` still there after one try: stop, and name it in step 6.
6. **When no `fix` is left, tell the user.** The `reason` of your last upload says which case it is:

   | `reason` starts with | Say |
   |---|---|
   | "kept as a preview, not on the tab bar and not saved yet" | "Open the preview and add it to your tabs" (「미리보기를 열어 보고 탭에 추가해 주세요」). Where it sits after that → guide/place |
   | "kept as a preview: the saved screen … is unchanged until the person presses save" | "Open the preview and press Save" (「미리보기를 열어 보고 저장을 눌러 주세요」) |
   | "saved in the draft, not live" | It shows in the tab once they save the edit |
   | neither (a routine, or a conversation whose app shows no previews) | What changed, in one line; it is already live |

   Then name each `unknown` check and each `look` still there as something to see on the phone. Say that length was checked with today's data only.

## Reference

| `check` | Finds | Read |
|---|---|---|
| `data` | A bundle never put, another shape, a cell with no value | → guide/data |
| `empty` | What stands there with no rows | → guide/empty |
| `many` | Too many rows on one screen | → guide/links |
| `long-text` | Text cut on a 393-wide phone. Measured: `list`, `table`, `status`, `rank`, `stats` tiles, `button` labels. Charts are `unknown`; other blocks are not measured | → guide/design-rules |
| `narrow` | The same text cut on a 320-wide phone | → guide/design-rules |
| `large-type` | The same text cut with large text on | → guide/design-rules |
| `no-link` | A link to a screen that does not exist | → guide/links |
| `taps` | A row that looks like an input, a button that promises to write but opens a chat, a check that cannot be pressed | → guide/no-fit; what a tap does → guide/actions |
| `refresh` | Nothing brings new data, or the refresh does not fit the bundle. A list only the user fills gets none: leave it | → guide/refresh |
| `old-app` | A part the last released apps do not know. On a `list` with `notes`: keep the list and tell the user | → guide/components, → guide/notes |
| `emphasis` | More than one primary button, many large numbers or colors | → guide/design-rules |
| `type-sizes` | Three text sizes one under another | → guide/design-rules |
| `wording` | The title said twice, values joined with a dot, an emoji for an icon | → guide/design-rules |
| `theme` | Colors in dark and light. Always `unknown` | → guide/design-rules |

## Rules

| Rule | Why |
|---|---|
| Never say a check passed when its `result` is `unknown` | The deck could not tell; only the phone shows it |
| Never say "I made it", "it is added", or "it is changed" while the `reason` starts "kept as a preview" | Nothing is in the tabs until the user adds or saves it |
| Fix every `fix`. Decide each `look`; do not skip it unread | `fix` is wrong as it is; `look` is wrong unless it was asked for |
| Fix only what a check names. Do not add blocks while fixing | A new block brings new findings, and the user did not ask for it |
| Stop at the third `fix` of one check at one place, and at a `look` that one try did not clear | Another try with the same idea fails the same way |
| Pass `note` on in the user's language, without guessing a cause | The note is a fact from the deck; a guess can be wrong |
| Check with `ui.view`. Never upload a test spec to see what happens | Every upload replaces the preview the user is looking at |

## Next

| If | Read |
|---|---|
| The upload in step 4 is rejected | → guide/replies |
| A fix needs something no component does | → guide/no-fit |
