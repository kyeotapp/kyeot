## Rules

| Rule | Why |
|---|---|
| Put one `period` above the blocks that read the picked period, on the same screen. | Its choice (day, week, month, or dates) and its arrows change all of them at once. |
| Without a `period` on the screen those blocks show this week. | Nothing on the screen picks another. |
| Do not write costs into a bundle to show them → guide/data | The app computes these values itself. |
| Do not put `period` in a sheet → guide/links | It is rejected. |
| Keep `hideWhenEmpty: true` on the blocks → guide/empty | With no costs yet only `period` stays, and it says why. |
| Older apps say an update is needed in place of `period` and `budget`. | They do not know these blocks. |

## Values of the picked period

Each path is `deck.costs.picked.` and a name below → guide/data. Amounts are USD.

| Name | Slot | Meaning |
|---|---|---|
| `label` | text | Title with the period, "Spent this week" |
| `cost`, `before` | number | Cost of the period, and of the one it is compared with |
| `beforeLabel` | text | Name of the compared one |
| `decimals` | number | Decimals that fit `cost` |
| `counts` | items | Sessions, tokens, average, for `stats` |
| `dailyTitle`, `daily` | text, items | Title and cost per day, for `bars` |
| `today` | number | Cell of today in `daily`, for `mark` |
| `groups`, `group` | items, text | Days, weeks, months, for the period buttons of `bars`, and the one shown first → guide/charts |
| `sourcesTitle`, `sources` | text, items | Title and cost by source, for `hbars` |
| `forecastTitle`, `forecast` | text, items | Title and expected cost of the next days, for `hbars` |

## Example

```json block
{ "type": "stat", "label": { "$data": "deck.costs.picked.label" }, "unit": "USD", "better": "down",
  "value": { "$data": "deck.costs.picked.cost" }, "compare": { "$data": "deck.costs.picked.before" },
  "compareLabel": { "$data": "deck.costs.picked.beforeLabel" }, "decimals": { "$data": "deck.costs.picked.decimals" } }
```
