## Rules

| Rule | Why |
|---|---|
| Item `tone` is `ok`, `warn`, `danger`, or `info`. | The deck does not check it. An unknown value is saved and drawn as a grey dot. |
| Put text you want shown in `title` or `subtitle`, not in `tone`. | `tone` only sets the dot. |
| Item `color` sets the dot color. | It overrides `tone`. |

## Example

```json block
{ "type": "timeline", "title": "Deploys", "items": { "$data": "deploys.log" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=deploys
{ "log": [ { "time": "09:10", "title": "Deploy started", "tone": "info" }, { "time": "09:14", "title": "Deploy finished", "subtitle": "4 min", "tone": "ok", "tags": ["v1.4.2"] } ] }
```
