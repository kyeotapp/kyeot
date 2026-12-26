## Rules

| Rule | Why |
|---|---|
| Item `state` is `ok`, `warn`, `danger`, or `off`. | It only sets the traffic-light color. The deck does not check it: an unknown value is saved and drawn as a grey light with that text. |
| Still put text like "Normal" in `note`. | A known `state` shows no text of its own. `showNote: false` hides the notes. |
| Item `color` replaces the `state` color. | It is used instead of the `state` color. |

## Example

```json block
{ "type": "status", "title": "Services", "items": { "$data": "uptime.services" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=uptime
{ "services": [ { "label": "API", "state": "ok", "note": "Normal" }, { "label": "Backups", "state": "warn", "note": "Last run 2 days ago", "tags": ["Nightly"] } ] }
```
