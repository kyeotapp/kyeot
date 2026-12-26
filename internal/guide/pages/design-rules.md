# Design rules for a screen

Use this page when: you write or change a spec, before you upload it.
Not for: which component to pick → guide/components; what a tap does → guide/actions; hiding an empty block → guide/empty.

The app theme sets fonts, spacing, and where text breaks. A spec decides only which blocks there are, their text, and a few options. Every rule below names the option it is about.

## Steps

1. **Write the spec with only the blocks the user asked for.** Leave every option at its default.
   Check: each block answers something the user said.
2. **Go down the Rules table once, block by block.** Fix each row that does not hold.
   Check: one main button at most, one block with a chosen `color` at most, no `#RRGGBB`.
3. **Read every visible text once more:** `title`, `label`, `text`, `note`, `emptyText` (→ guide/empty), and the text inside the bundle.
   Check: no decoration marks, no emoji used as an icon, no sentence that explains the screen.
4. **Upload.**
   ```call ui.put
   <the whole screen spec>
   ```
   Check: the reply is `ok`, and you read its `reason`.

## Rules

| Rule | Why |
|---|---|
| One thing stands out per screen. At most one `kind: "primary"` on a `button` or `refresh` → guide/actions. Outside charts, set `color` on at most one block; the others keep the default | When several things are emphasized, none is |
| At most two of `stat`, `gauge`, `countdown` per screen. Keep one large and put the other numbers in `stats` or `keyvalue` | Many large numbers compete, and none reads as the answer |
| The first block does not repeat the screen `title` in its `title`, `label`, or `text` | The title is already on top of the screen |
| `ok`, `warn`, `danger` (and `tone`, `state`, `valueTone`) say good, caution, bad. Use them only when the value has that meaning, never to decorate | The user reads red as a problem |
| Size options are `text.size`, `list.valueSize`, `stats.style`, `button.size`. Keep them at the default. Set at most one of them in one block, and only for the value the screen is about | More than two text sizes in one block hide what matters |
| To rank two pieces of text, use color first (`valueTone`, an item `color`), then bold in a `text` block, and a size option last | Color separates without making the layout jump |
| Never write `#RRGGBB`; use a color name → guide/components | Names change with light and dark; a fixed value can vanish on one of them |
| Add no `text`, `heading`, `note`, or `caption` that explains how the screen works ("Tap a row to see more"). Keep a `note` only for a fact the user needs to decide | The user asked for content, and explanations read as clutter → guide/new-screen |
| Add no `badges` block and no item `tags` such as "New" or "Hot" unless the label comes from the data | A label with no rule behind it is noise |
| No emoji in `title`, `label`, or item text to stand for an icon. Icons come from `icon` names only → guide/icons | An emoji looks different on each phone and does not follow the theme |
| No `·`, `•`, `\|`, `—`, `→`, `✓`, `›`, `>` in visible text as a separator or decoration. List with commas. Put two values in two fields (`value` and `subtitle`), not in one joined string | Marks used as decoration make text harder to read, and the app draws its own chevrons |
| Add a `divider` only where the user asked for one; never one between every block | Blocks are already spaced apart |
| A `button` `label` names the result in one or two words: a verb and its object ("Add expense", "Delete done"). Never "OK", "Yes", "Go", "Click here" | The user must know what happens before they tap |
| A control does what its label says. For what a tap does read → guide/actions; when no component does the action read → guide/no-fit | A button that only looks like an input reads as broken |
| A button that deletes or cannot be taken back gets `kind: "danger"` or no `kind`, never `primary`, and its `label` names what is deleted | People tap the most visible button without reading it |
| An `emptyText` says what is missing and the one thing that fills it ("No expenses yet. Tell me one to add it"). No apology, no "!", no emoji. Which block gets one → guide/empty | The user needs the next step, not a mood |
| Keep a `table` to 3 columns or fewer. Keep `stats` to 2 or 3 items. Keep a `pick` to 5 items or fewer when they must show at once | On a 320-wide phone a wider table scrolls sideways, a fourth number is squeezed, and a sixth pick item turns the row into a scrolling strip |
| Keep labels short: `stats` and `table` header labels fit one line; a list `subtitle` shows two lines | Longer text is cut at the end, more so when the user's text size is large |
| Never put a line break or spaces inside a word to shape a line | The app breaks lines by word itself, also in Korean |

## Reference

A deleting button that follows the rules:

```json block
{ "type": "button", "label": "Delete done", "kind": "danger", "say": "Delete the to-dos that are done" }
```

## Next

| If | Read |
|---|---|
| A button should send without opening a conversation, or needs an undo | → guide/actions |
| The user wants to type, pick a date, or add an item on the screen | → guide/no-fit |
| A block can be empty | → guide/empty |
| Color names and the options many components share | → guide/components |
| A rejected upload, or a `reason` you do not understand | → guide/replies |
