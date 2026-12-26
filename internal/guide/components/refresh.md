## Rules

| Rule | Why |
|---|---|
| For when to add one, and which of `say`, `routine`, `data` to set, read → guide/refresh. | The refresh rules live there. |
| Leave `label` out for the plain word. | The default is "Refresh" in the app's language. |
| Pick `style`: `button`, `icon`, or `text`. | `button` is a big button (default). `icon` is a round icon next to the refresh time. `text` is one line of text. |
| `bundles` is an array of sensor bundle names. | It refreshes several sensor bundles with one button. Who may use it → guide/refresh. |

## Example

```json block
{ "type": "refresh", "label": "Recalculate now", "style": "text", "say": "Recalculate the revenue tab numbers now", "data": "revenue" }
```
Visible strings in examples are English samples: write them in the user's language.
