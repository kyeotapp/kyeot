## Rules

| Rule | Why |
|---|---|
| Item `color` colors the value. | It is the value color, not the name's. |
| Item `tags` adds small chips beside the name. | Each is text or `{label, color}`. |

## Example

```json block
{ "type": "keyvalue", "title": "Server", "items": { "$data": "server.facts" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=server
{ "facts": [ { "label": "Version", "value": "1.4.2", "tags": ["Latest"] }, { "label": "Disk left", "value": "12 GB", "color": "warn" } ] }
```
