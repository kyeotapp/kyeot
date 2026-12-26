## Rules

| Rule | Why |
|---|---|
| Put the list in a bundle. The spec holds only the placeholder. | Data lives in bundles → guide/data. |
| Item `state` is `connected`, `expired`, `error`, or `off`. | The deck does not check it. An unknown value is shown as "Not connected". |
| Item `icon` is a Feather icon name. | `showAccount: false` hides the account line. |
| Item `action` is `{label, say or url (https), kind}`. Give it either `say` or `url`, whichever the user wants. | A `url` opens directly in the phone's browser. What a `say` tap sends → guide/actions. |
| `action.kind` is `accentSoft`, `primary`, `tonal`, or `danger`. | It is not checked. An unknown value is drawn as `tonal`. |
| Tell the user once when the `url` is a login URL that sends its result back to this computer. | Opened on the phone, such a login will not finish. |

## Example

For "Show the apps connected to me" (「나한테 연결된 앱 보여 줘」):

```json block
{ "type": "connections", "title": "Connected apps", "items": { "$data": "apps.list" } }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=apps
{ "list": [
  { "name": "Google Calendar", "state": "connected", "account": "me@example.com", "icon": "calendar" },
  { "name": "Gmail", "state": "off", "icon": "mail", "action": { "label": "Connect", "say": "Connect Gmail", "kind": "primary" } } ] }
```
