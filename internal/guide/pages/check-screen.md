# Check a screen before the user sees it

Use this page when: you uploaded a new or changed screen in a conversation and have not told the user yet.
Not for: a rejected upload → guide/replies; writing the spec → guide/new-screen, → guide/edit-screen; only numbers changed → guide/data.

A screen uploaded in a conversation is kept as a preview. The user sees it under your answer and adds or saves it themselves. The report is `{id, title, state, checks, blocks}`; `state` is `preview` or `saved`. Each check has `check`, `result`, `at` (the place, such as `blocks[1].items.0.title`), `text` (the text in question), and `note` (one line of fact). Every check name appears at least once.

## Steps

1. **Ask for the report.**
   ```call ui.view id=<screen id>
   ```
   Check: the reply is `ok` and has `checks`. If not, tell the user the screen could not be checked, and stop.
2. **Read `blocks` top to bottom.** `shows` is the text the user reads. Each `press` says what a tap on `on` does: `does` is `screen`, `sheet`, `url`, `chat`, `send`, `run`, `input`, or `nothing`, and `then` says it in words → guide/actions.
   Check: every button whose label promises to add, write, or pick has `does: "input"`. With `chat` or `nothing` it only imitates an input → guide/no-fit; what each tap does → guide/actions.
3. **Go through `checks` from top to bottom.** Skip none.
   - `ok`: nothing to do.
   - `fix`: wrong as it is. Read the page the Reference table names, then change the place in `at`.
   - `look`: may be meant. Keep it when the user asked for exactly that; otherwise fix it the same way.
   - `unknown`: change nothing. Keep its name and `note` for step 6.
4. **Upload all fixes in one upload, then ask for the report again.**
   ```call ui.put
   <the whole screen spec with the fixes, same id>
   ```
   A fix in the data goes up as the whole bundle → guide/data.
   Check: the reply is `ok`, and you read its `reason`. Then do step 1 again.
5. **Count.** When the same check is `fix` for the third time, stop fixing. Tell the user its `note` as is, and ask what they want.
6. **When no `fix` is left, tell the user.** The `reason` of your last upload says which case it is:

   | `reason` starts with | Say |
   |---|---|
   | "kept as a preview, not on the tab bar and not saved yet" | "Open the preview and add it to your tabs" (「미리보기를 열어 보고 탭에 추가해 주세요」). Where it sits after that → guide/place |
   | "kept as a preview: the saved screen … is unchanged until the person presses save" | "Open the preview and press Save" (「미리보기를 열어 보고 저장을 눌러 주세요」) |
   | neither (an upload outside a conversation, such as a routine) | What changed, in one line; it is already live |

   Then name each `unknown` check, and each `look` you kept, as something to see on the phone.

## Reference

| `check` | Finds | Read |
|---|---|---|
| `data` | A bundle never put, another shape, a cell with no value | → guide/data |
| `empty` | What stands there with no rows | → guide/empty |
| `many` | Too many rows on one screen | → guide/data |
| `long-text` | Text cut on a 393-wide phone. Charts: `unknown` | → guide/design-rules |
| `narrow` | Text cut on a 320-wide phone | → guide/design-rules |
| `large-type` | Text cut with large text on | → guide/design-rules |
| `no-link` | A link to a screen that does not exist | → guide/links |
| `taps` | A row that only looks like an input, a button that promises to write and opens a chat, a check that cannot be pressed | → guide/no-fit; what a tap does → guide/actions |
| `refresh` | Nothing brings new data, or the refresh does not fit the bundle | → guide/refresh |
| `old-app` | A part the last released apps do not know | → guide/components |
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
| Stop after the same check is `fix` three times | A fourth try with the same idea fails the same way |
| Pass `note` on in the user's language, without guessing a cause | The note is a fact from the deck; a guess can be wrong |
| Check with `ui.view`. Never upload a test spec to see what happens | Every upload replaces the preview the user is looking at |

## Next

| If | Read |
|---|---|
| The upload in step 4 is rejected | → guide/replies |
| A fix needs something no component does | → guide/no-fit |
| The user wants the screen in the tab bar, or moved | → guide/place |
| The user wants the earlier version back | → guide/versions |
