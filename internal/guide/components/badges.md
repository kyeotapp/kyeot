## Rules

| Rule | Why |
|---|---|
| Item `tone` is `ok`, `warn`, `danger`, `info`, or `neutral`. | The deck does not check it. An unknown value is saved and drawn as `neutral`. |
| Item `color` sets the badge color. | It overrides `tone`. |

## Example

```json block
{ "type": "badges", "title": "Labels", "items": [ { "label": "In review", "tone": "warn" }, { "label": "Released", "tone": "ok" }, { "label": "Beta", "color": "purple" } ] }
```
Visible strings in examples are English samples: write them in the user's language.
