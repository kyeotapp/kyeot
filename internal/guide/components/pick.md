## Rules

| Rule | Why |
|---|---|
| `items` is 2 to 20 `{key, label, ...values}`, usually `{"$data": "<bundle>.list"}`. | Each choice carries its own values beside `key` and `label`. |
| Keep the first choice's values at the outer keys of the bundle. | Blocks below the pick read `<bundle>.<key>` from the picked choice first, then from the outer bundle. |
| Set `label` to what the choices are, such as "App". | It is read aloud. |
| Put one `pick` on a screen. | A second one is rejected. 6 or more choices scroll sideways. |

## Example

```json spec
{ "version": 1, "id": "installs", "title": "Installs", "icon": "iphone", "blocks": [
  { "type": "pick", "label": "App", "items": { "$data": "apps.list" } },
  { "type": "stat", "label": "Installs today", "value": { "$data": "apps.installs" } },
  { "type": "refresh", "say": "Read today's installs again", "data": "apps" } ] }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=apps
{ "installs": 120,
  "list": [ { "key": "kyeot", "label": "Kyeot", "installs": 120 }, { "key": "memo", "label": "Memo", "installs": 45 } ] }
```
