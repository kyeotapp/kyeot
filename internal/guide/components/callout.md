## Rules

| Rule | Why |
|---|---|
| `color` replaces the `tone` color. | Without it the color follows `tone`. |
| `showIcon: false` hides the icon. | It is on by default. |
| For a callout that reports missing data or an error, think of a retry button under it → guide/refresh. | The user can then retry on the spot. |

## Example

```json block
{ "type": "callout", "tone": "warn", "title": "Couldn't read today", "text": "Showing yesterday's numbers.", "hideWhenData": "prices" }
```
Visible strings in examples are English samples: write them in the user's language.
