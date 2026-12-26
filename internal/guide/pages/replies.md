# Read a reply

Use this page when: a reply came back with a `reason`, or was rejected, and the page you are on does not say what to do.
Not for: a message that came from a button on a screen → guide/from-the-app.

## Reference

Every writing call answers with `{ "ok": true, "id": "revenue" }`. For a bundle, `id` is the bundle name.

| Reply | Meaning |
|---|---|
| `ok` is true, no `reason` | Saved as you asked |
| `ok` is true with a `reason` | Saved, but handled differently from what you asked, or something will stay empty |
| `ok` is false with a `reason` | Rejected. Nothing was saved by that call |
| Status 503 from a local bridge | The bridge is not connected to the deck. Tell the user as is |
| Status 504 from a local bridge | The deck did not answer within 5 seconds. Tell the user as is |

The deck writes `reason` in Korean or English, whatever your language is.

| `reason` says | Do |
|---|---|
| A value, a date, a bundle name, or a `deck.` path will stay empty; a path does not match | Fix it and upload again before you report the work as done → guide/data |
| The tab bar is full, the screen went outside it (it lists the current tabs) | Tell the user as is → guide/place |
| Values are fixed in the spec | Move them to a bundle, unless the user asked for a fixed snapshot → guide/data |
| A bundle is read but has no refresh | Add one → guide/refresh. A list only the user fills: leave it |
| A refresh sits on a list the user keeps | Take the `refresh` out and upload the screen again → guide/refresh |
| The write is saved in the draft | Tell the user it shows in the tab once they save |
| "kept as a preview, not on the tab bar and not saved yet" | The screen waits under your answer. Do not say it was added → guide/check-screen; where it sits once added → guide/place |
| "kept as a preview: the saved screen … is unchanged" | The saved screen stays until the user presses Save. Do not say it is changed → guide/check-screen |
| The server picked an icon | Nothing to fix |
| `blocks[2]: ...` | That block is wrong (counted from 0). Read its card, such as → guide/component/list |

## Steps

1. **Read `ok` and `reason`**, also when `ok` is true.
   Check: you can say in the user's language what the `reason` means.
2. **If the reply has a `guide` field, read the page it names.** `"guide": "links"` is → guide/links; `"guide": "component/button"` is → guide/component/button.
3. **`ok` with a `reason`:** find the row in the table above. Fix what will stay empty and upload again; tell the user what the deck handled differently.
4. **Rejected:** fix what the `reason` names and upload again.
   Check: the new reply is `ok`.
5. **Rejected three times for the same reason:** stop and show the user the reason.
6. **A bundle you uploaded for a screen that was then rejected is already saved.** Tell the user that no screen uses it yet. Remove it only if they agree → guide/remove.
   ```call data.remove name=revenue
   ```

## Rules

| Rule | Why |
|---|---|
| Read `reason` even when `ok` is true | The deck accepted the call but may have handled it differently, and only `reason` says so |
| Tell the user what the `reason` means, in their language | The deck writes it in Korean or English, not always the user's language |
| Stop after the same reason rejects three times | The same fix is not working; the user needs to see the reason to decide |
| Do not remove a leftover bundle before the user agrees | Bundles have no versions, so a removed bundle cannot be restored |

## Next

| If | Read |
|---|---|
| The `reason` names a component or a property | → guide/components |
| The `reason` is about a tap, a sheet, or a web address | → guide/links |
| The `reason` says a row the user moved was left in place | → guide/template/reading |
| The `reason` is about a composite part | → guide/parts |
| The `reason` says a screen is locked or still used | → guide/remove |
