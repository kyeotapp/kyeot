## Rules

| Rule | Why |
|---|---|
| Leave `targets` out to filter the list components below the box, up to the next search box. | The search box filters in the app without asking the server. |
| Set `targets` to the `title` of the lists to filter. | Only lists with that `title` are filtered. A `title` that is not on this screen makes the deck reject the spec. |
| Set `fields` to the field names to search; for a table, the column names. | Without `fields` it searches all visible text (title, subtitle, value, tags). |

## Example

For "Let me search the order list" (「주문 목록에서 찾을 수 있게 해 줘」):

```json spec
{ "version": 1, "id": "orders", "title": "Orders", "icon": "cart", "blocks": [
  { "type": "search", "placeholder": "Search by name or category", "targets": ["Orders"], "fields": ["title", "tags"] },
  { "type": "list", "title": "Orders", "items": { "$data": "shop.orders" } },
  { "type": "refresh", "say": "Read the order list again", "data": "shop" } ] }
```
Visible strings in examples are English samples: write them in the user's language.

```json bundle=shop
{ "orders": [ { "title": "Stickers x3", "subtitle": "11/24", "value": "9,000", "tags": ["Stationery"] },
              { "title": "Mug", "subtitle": "11/25", "value": "14,000", "tags": ["Kitchen"] } ] }
```
