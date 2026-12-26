## Rules

| Rule | Why |
|---|---|
| Expect empty `picks` at first. | The template starts with auto picks off. The turn-on and turn-off messages from the app say what to change. |
| Once turned on, write a `picks` row as `{title, subtitle, reason, link{title, sheet[...]}}`. | `subtitle` is the topic and source. `reason` is why it was picked. |
| Read the bundle again right before you put new picks, and leave out rows already in `saved`, `read`, or `archive`. | The user saves a pick in the app without you, and unsaves it there too: the server moves the row between `picks` and `saved`. |
| Put no save or unsave button in a row's `sheet`. | The app draws its own. Older rows may still have one, and the app hides it. |
| When the `reason` says "사용자가 옮긴 줄이라 그대로 뒀다: <title>", tell the user that row stays until they move it in the app. | A row the user moved stays where they put it even if your put has it elsewhere. |
| Turn auto picks on and off through `rules` alone. | Filled `rules` hides the turn-on row and keeps the "Recommended" block on screen even with no `picks` yet. Empty `rules` brings the row back. |
| Ignore an `auto` list in an older bundle. | Nothing reads it. |

## Example

One `picks` row:

```json
{ "title": "How small teams ship", "subtitle": "Product, example.com", "reason": "You saved two posts on shipping",
  "link": { "title": "How small teams ship", "sheet": [ { "type": "text", "text": "A short summary of the post." },
            { "type": "link", "title": "Open the page", "url": "https://example.com/a" } ] } }
```
Visible strings in examples are English samples: write them in the user's language.
