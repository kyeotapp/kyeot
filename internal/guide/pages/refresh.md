# Refresh button

Use this page when: a screen needs a button that reloads its numbers without leaving the screen, or the user says a refresh button did nothing.
Not for: any other button → guide/actions; a refresh message that just arrived → guide/from-the-app; an update at a set time every day → guide/schedule.

## Steps
1. **Decide whether the screen gets one.** A screen whose bundle you or a routine can compute again gets one `refresh` block. A list only the user fills (notes, saved links, to-dos they tell you) has nothing to compute again and gets none.
   Check: you can name the bundle the button reloads.
2. **Pick the fields from who computes the numbers.**

   | Who computes | Fields |
   |---|---|
   | A scheduled job that calls no model | `routine` with that routine's id, `data` with the bundle name it uploads. No model call, so no cost |
   | You | `say` with a refresh request sentence, `data` with the bundle name. Each tap creates a conversation |

   Both `routine` and `say` may be set: the app uses `routine` if it can run the routine directly, otherwise `say`.
   Check: the block has `routine` or `say`. A block with none of `say`, `routine`, `data`, `bundles` is rejected; one with only `data` is accepted but is the sensor form (see Rules).
3. **Add the block and upload the screen.**
   ```json block
   { "type": "refresh", "label": "Recalculate now", "say": "Recalculate the revenue tab numbers now", "data": "revenue" }
   ```
   Visible strings in examples are English samples: write them in the user's language.
   ```call ui.put
   <the whole screen spec, with the refresh block among its blocks>
   ```
   Check: the ack is ok. Read its `reason`. In a conversation the screen is kept as a preview: check it before you tell the user → guide/check-screen.
4. **When a tap's message arrives, upload the bundle.** The steps are on → guide/from-the-app.
   ```call data.put name=revenue
   <the whole bundle with current values>
   ```
   Check: the ack is ok. The button on the screen finishes only when the bundle is uploaded.
5. **When the user says they pressed refresh and nothing changed, read the screen and its bundles.**
   ```call ui.list
   ```
   The bundle is a list the user keeps: the button was a mistake. Take the `refresh` block out (step 3, no need to ask) and tell the user the list is theirs. Otherwise check that `data` names the bundle the screen reads and that `routine` or `say` is set, fix the block, and upload the bundle now (step 4).
   Check: `data.<name>.updatedAt` in `ui.list` is newer than before.

## Reference
| Fact | Detail |
|---|---|
| On a tap | The block stays on the screen, switches to "refreshing…", and finishes when the `data` bundle is uploaded again |
| With `say` | The `say` goes to you at once, with no draft and no question. This is the one exception to how buttons send → guide/actions |
| What the app adds after the `say` | "Sent from the refresh button on the "<title>" screen (id <id>)." (「<title>」 화면(id <id>)의 갱신 단추에서 보냈어요.) and the bundle names |
| With `routine` | The app runs the routine directly. No message reaches you |
| With only `data` | Reserved for Kyeot sensor bundles. The tap sends no text: the server measures again itself, or sends a `data.refresh` message with the bundle name to a connection that declared it |
| When it fails | No upload: the button ends in an error, or times out after about two minutes |
| Other properties | `label` (default "Refresh" in the app's language), `bundles` (array of sensor bundle names, several with one button), `kind`, `style` (`button`: big button, default; `icon`: round icon next to the refresh time; `text`: one line of text) |

## Rules
| Rule | Why |
|---|---|
| A button that reloads numbers is `refresh`, not `button`, also when it is labeled "Refresh" (갱신, 새로고침) | A `button` opens a conversation draft; `refresh` stays on the screen and waits for the bundle |
| Do not make a `refresh` with only `data` | That form is for Kyeot sensor bundles |
| Add no `refresh` to a list only the user fills (a notes list → guide/notes, or a `list` with `remove`), and leave it that way when a `reason` says the bundle has no refresh. If one is already there, take it out | The button's message asks to rebuild the bundle, and that upload overwrites what the user wrote |
| A routine behind a refresh button uploads on every run that could read its source, also when the source has nothing yet: same shape, empty lists or zeros | The refresh succeeds only when the bundle is uploaded |
| When the source could not be read, do not upload made-up zeros; leave the bundle as it is | Zeros would look like real values |
| Do not let a job behind a refresh button skip a run because its input did not change → guide/schedule | The skipped run uploads nothing, so the button times out |
| On a refresh message, rebuild exactly the named bundles; do not look for the screen elsewhere or change its spec | The message is the whole task |
| How many `primary` buttons a screen may have → guide/design-rules | One rule, one page |

A `refresh` right below a block that shows empty data or an error (`callout`, a computed list that may be empty) lets the user retry on the spot.

## Next
| If | Read |
|---|---|
| A refresh message arrived | → guide/from-the-app |
| The numbers should also update every day, or a routine uploads the bundle | → guide/schedule |
| The bundle's shape or paths | → guide/data |
| All properties and limits of the block | → guide/component/refresh |
