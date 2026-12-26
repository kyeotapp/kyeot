# Change a tab that exists

Use this page when: the user asks to change a screen they already have, or the conversation came from a tab's edit state ("Edit by talking").
Not for: a tab that does not exist yet → guide/new-screen; a message sent by a refresh button, a tick, or a quiet button → guide/from-the-app; going back to an earlier version → guide/versions.

A conversation from the edit state starts with a note such as "This conversation is about the screen "Habits" (id habits)" (「이 대화는 사용자 앱의 「습관」 화면(id habits)을 고치는 대화예요」). The person watches that tab, drawn full size, while you work.

## Steps

1. **Read the screen as it is saved.** Take the id from the note, or find the screen by its title.
   ```call ui.list
   ```
   Check: you have that screen's `spec` and the bundles it reads.
2. **Read the extra lines of the message.**
   - A "Request from the screen" line is the instruction of the entry they pressed. Follow it together with their words.
   - A line "The person picked one block before speaking: blocks[N] ..." names the block they mean by "this". N is its place in the screen you saved. A block drawn by a composite part also names the part: change that part → guide/parts.
3. **Decide what changes.**
   - The look or the blocks change: change the spec, and check it against → guide/design-rules.
   - The slots come from data (such as `metrics.cards`): change the bundle and leave the spec alone.
   - What they sent is an item to keep (a link, a note, a to-do), not a change to the screen: add it to the bundle the list reads and leave the spec alone. If that list has `"notes": true`, read → guide/notes.
   - A component you have not used yet: read → guide/components and its card first.
4. **Upload the change.** A spec goes up again with the same id and becomes a new version. Leave the `template` key out of the spec.
   ```call ui.put
   <the whole spec from step 1 with your change, same id>
   ```
   A bundle goes up whole; a part of a bundle cannot be sent → guide/data.
   ```call data.put name=metrics
   <the whole bundle from step 1 with your change>
   ```
   Check: the reply is `ok` and you read its `reason`. A `reason` that starts "kept as a preview": the saved screen is unchanged until the person presses Save; check it → guide/check-screen. A `reason` that says it is saved in the draft: the person is editing that tab, and it shows once they save the edit. Rejected → guide/replies.
5. **Say what is ready to look at,** in the words → guide/check-screen gives. Say that it is changed only when the `reason` has no "kept as a preview" and no "saved in the draft".

## Rules

| Rule | Why |
|---|---|
| Start from the saved spec in `ui.list`, not from memory | The user may have changed the screen since you last wrote it, and the same id replaces all of it |
| A tab made from a template is changed the same way when the user asks; filling it is not a change → guide/templates | The deck does not save a template again over a tab that is already there |
| Keep the same `id` | A different id makes a second screen instead of changing this one |
| Leave `template` out when you rewrite a screen; never invent one | The app sets it to the template the tab came from, and the server keeps the saved one |
| Change only what was asked; offer other ideas in a sentence | The user reads extra controls as clutter |
| An item to keep goes into the bundle, not into the spec | The list reads its rows from the bundle; text written into the spec never changes |

## Next

| If | Read |
|---|---|
| The change needs something no component does | → guide/no-fit |
| Add or change a refresh button | → guide/refresh |
| Add a button and you are not sure what a tap does | → guide/actions |
| Move the screen into or out of the tab bar, or reorder tabs | → guide/place |
| A block that hides when empty | → guide/empty |
| "Undo that", "go back" | → guide/versions |
| The user wants to see other ways the screen could look | → guide/options |
