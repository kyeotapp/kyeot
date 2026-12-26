# Composite parts

Use this page when: the same group of blocks repeats on two or more tabs and you want to name it once, or you edit a part that exists.
Not for: a shape used on one tab only → guide/new-screen; deleting a part → guide/remove; the properties of one component → guide/components.

## Reference

A composite part is a named template that bundles several basic components. The deck expands it before it sends a screen to the app, so the app receives only basic components. The limits are on this page; the block that calls a part is on → guide/component/use.

| Field | What goes in |
|---|---|
| `version` | `1` |
| `id`, `title` | Same form as a screen id and title |
| `params` | 1 to 12 named parameters: `{kind, required, default, sample}`. `kind` is the kind of the property the parameter fills (`text`, `number`, `items`, …). `sample` is the preview value the user sees in the app |
| `blocks` | 1 to 20 basic components. A value that changes per tab is written `{"$param": "<name>"}` |

Limits: up to 20 parts per agent. A screen with its parts expanded still has at most 60 blocks and 64KB.

## Steps

1. **Check that the shape repeats.** Read the current screens and parts; current parts are in `parts` of the answer.
   ```call ui.list
   ```
   Check: at least two tabs use, or will use, the same shape. If only one does, stop and keep basic components.
2. **If the part exists already and you are changing it, tell the user first which tabs change.** Every screen that uses the part changes with it.
   Check: the user knows which tabs change.
3. **Write the part and upload it.** Make a parameter only for a value that changes per tab. Keep fixed text and colors inside the part. Uploading an id that exists makes a new version.
   ```call ui.part.put
   {"version": 1, "id": "money-card", "title": "Money card",
    "params": {
      "label": {"kind": "text", "required": true, "sample": "App revenue"},
      "value": {"kind": "number", "required": true, "sample": 1200000},
      "daily": {"kind": "items"},
      "ask":   {"kind": "text", "default": "Tell me more about this month's revenue"}},
    "blocks": [
      {"type": "stat", "label": {"$param": "label"}, "value": {"$param": "value"}, "unit": "KRW"},
      {"type": "bars", "items": {"$param": "daily"}},
      {"type": "button", "label": "Details", "say": {"$param": "ask"}}]}
   ```
   Visible strings in examples are English samples: write them in the user's language.
   Check: the reply is ok. A rejection names what is wrong; a new version is also rejected when a screen that uses the part no longer expands with it.
4. **Call the part from each screen with one `use` block, then upload the screen.**
   ```json
   {"type": "use", "part": "money-card", "with": {"label": "App revenue", "value": {"$data": "revenue.ranges.1.head.value"}, "daily": {"$data": "revenue.ranges.0.items"}}}
   ```
   ```call ui.put
   <the screen spec that holds the use block>
   ```
   Check: the reply is ok. In a conversation the screen is kept as a preview: check it before you tell the user → guide/check-screen.

## Rules

| Rule | Why |
|---|---|
| Extract a part only when the same shape repeats on two or more tabs | With one tab a part only adds a step; basic components do the same |
| Upload the part first, then the screen | A screen that calls a part the deck does not have is rejected |
| Give each parameter the `kind` of the property it fills | A mismatch is rejected |
| Use every parameter you declare | A declared but unused parameter is rejected |
| Do not put `use` inside a part | A part inside a part is rejected |
| Pass in `with` only names the part declares, and every `required` one | Unknown names and missing required ones are rejected |
| Tell the user which tabs change before you edit a part | One edit changes every screen that uses it |

## Next

| If | Read |
|---|---|
| The user wants a part deleted | → guide/remove |
| You need the exact properties of `use` | → guide/component/use |
| A `$data` path in `with` stays empty | → guide/data |
| The reply was rejected and the `reason` is unclear | → guide/replies |
