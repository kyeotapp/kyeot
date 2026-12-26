# No component fits

Use this page when: the user wants to do something on a screen (type, draw, pick a date, upload a photo) and no component does it.
Not for: a bug in the Kyeot app itself (gestures, keyboard, input box, image viewer), which is outside what a screen can change; keeping notes or links on a tab → guide/notes.

A request for a tab, a screen, or its data is not a bug report, even when no component can do what the user wants. It is not filed as app feedback.

## Steps

1. **Read the component list again** → guide/components. Look for the action, not for a name you remember. If the user asked for the same thing before, the component may exist now.
   Check: no component in the list does the action.
2. **Say so in the same answer, in one sentence:** which action is missing. "There is no component for picking a date on a tab yet."
3. **Say what the screen can do without it.** Build that part only if the user wants it. Do not call the tab done.
4. **Offer to request the component.** Give the user a link that opens a filled-in request. Build it from this address, with each of the three values URL-encoded:
   ```
   https://github.com/kyeotapp/kyeot/issues/new?template=feature_request.yml&title=<title>&problem=<problem>&proposal=<proposal>
   ```
   | Value | What to write |
   |---|---|
   | `title` | "Component request: date picker on a tab" |
   | `problem` | What the user wants to do on the screen, and which components were checked |
   | `proposal` | What the component shows, what a tap or an entry does, what is saved and where |

   Check: the link has nothing personal in it, and you only gave it to the user.

## Rules

| Rule | Why |
|---|---|
| Never imitate a missing component with another one: a button that opens a chat (`say`, `chat` → guide/actions), a `refresh`, or a line of text telling the user to message you | It is not an input box, and the user reads it as broken |
| Do not end the turn having only written a note somewhere | The user asked for a tab and is waiting for an answer about it |
| Never submit the request yourself | It is public and goes only when the user presses submit |
| Put nothing personal in the request: no names, addresses, or the user's data | The request is public |
| Do not file the request as app feedback or a bug report | A request for a tab is never a bug report |

## Next

| If | Read |
|---|---|
| The user wants the part that can be built | → guide/new-screen |
| The part changes a screen that exists | → guide/edit-screen |
| The user wants to type rows into a list on the tab (notes, links, to-dos without ticks): a `list` with `notes: true` does it | → guide/notes |
| Typed rows that also need ticks or dates: say it is missing (step 2). Until then the user tells you the item and you add it to the bundle, also on the `todos` template | → guide/edit-screen |
