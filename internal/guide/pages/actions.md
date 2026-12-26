# What a button tap does

Use this page when: you put a `button` (or a `connections` action) on a screen and need to choose what a tap does.
Not for: a button that reloads numbers → guide/refresh; opening a screen or sheet from a row or a chart → guide/links; what to do when a tap's message reaches you → guide/from-the-app; the user wants to type, pick, or add on the screen → guide/no-fit.

## Steps
1. **Pick one behavior from the Reference table.** Start from what the user said the button is for.
   Check: the behavior is in the table. If none fits, stop and read → guide/no-fit.
2. **Write the button.** Text the user sees (`label`, `say`, `undo`, `sentText`, `note`) is in the user's language.
   ```json block
   { "type": "button", "label": "Details", "say": "Tell me more about this month's revenue" }
   ```
   Visible strings in examples are English samples: write them in the user's language.
   Check: a `quiet` button's `undo` names the thing to take back. Without an `undo` the app asks before it sends, which is also fine.
3. **Upload the screen with the button in it.**
   ```call ui.put
   <the whole screen spec, with the button among its blocks>
   ```
   Check: the ack is ok. Read its `reason`. In a conversation the screen is kept as a preview: check it before you tell the user → guide/check-screen.

## Reference
| Property | A tap does this | When the message reaches you |
|---|---|---|
| `say` | Opens a new conversation draft holding that message | Only after the user sends the draft. You handle it on your side and answer in the conversation |
| `say` with `quiet: true` and `undo` | Sends `say` at once as a hidden task and offers an undo | At once. The `undo` message arrives as a new task |
| `say` with `quiet: true`, no `undo` | The app asks first, then sends `say` as a hidden task | After the user confirms |
| `say` with `chat: true` | Opens the chat sheet tied to this tab ("Edit by talking") and sends nothing | When the user speaks there |
| `open` (a screen id) | Stacks that screen ("See details") | Nothing is sent |
| `open` with `as: "sheet"` | Shows that screen's blocks in a sheet | Nothing is sent |
| `sheet` (blocks) | Shows those blocks in a sheet titled `label` | Nothing is sent |
| `url` (https) on a `connections` item's `action` | Opens the address in the phone's browser | Nothing is sent |

Other `button` properties:

| Property | Effect |
|---|---|
| `kind` | `accentSoft`, `primary`, `tonal`, `danger` |
| `sentText` | With `quiet`: one line, 80 characters, shown instead of the "Sent to the agent" notice, such as "Auto picks turned off" |
| `size: "small"` | A small centered pill instead of a full-width button |
| `note` | One line, 80 characters: a small grey line under the button |

A `connections` item takes `action` `{label, say or url, kind}`. Example of a `say` action in a bundle:

```json
{ "name": "Gmail", "state": "off", "icon": "mail", "action": { "label": "Connect", "say": "Connect Gmail", "kind": "primary" } }
```

## Rules
| Rule | Why |
|---|---|
| Keep a `say` beside `open` and `sheet` | Older apps do not know `open` or `sheet` and fall back to `say` |
| Write a quiet button's `undo` so it names what to take back, such as the title | It arrives as a new task with no memory of the first one |
| Use `chat: true` only for an entry that changes the screen itself, such as a metric slot on an empty metric tab | It opens the screen's edit conversation, not a place to add items |
| Never use a `say` or `chat` button to add an item to a list (a note, a link, a to-do) → guide/no-fit | A button that opens a chat is not an input box, and the user reads it as broken |
| Use `size: "small"` and `note` together for a quiet entry such as a turn-on row | A full-width button draws more attention than a quiet entry should |
| How many `primary` buttons a screen may have → guide/design-rules | One rule, one page |
| Give a `connections` action either `say` or `url`, whichever the user wants | `say` lets you do the work on your side; `url` leaves the app for the browser |
| When a `url` is a login address that sends its result back to this computer itself, tell the user once that it will not finish on the phone | That address only works on this computer, and the phone's browser is not on it |
| A button labeled "Refresh" that reloads numbers is a `refresh` block, not a `button` → guide/refresh | A `button` opens a draft; `refresh` stays on the screen and waits for the bundle |

## Next
| If | Read |
|---|---|
| A tap's message arrived and you need to handle it | → guide/from-the-app |
| The button reloads numbers | → guide/refresh |
| The tap opens a screen, a sheet, or a web page | → guide/links |
| All properties and limits of the block | → guide/component/button, → guide/component/connections |
| The user wants to type or pick on the screen | → guide/no-fit |
