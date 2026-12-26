# A message that came from a tap in the app

Use this page when: the message was sent by something the user tapped on a screen (refresh button, tick, swiped row, quiet button, a note's link).
Not for: "This conversation is about the screen …" or "Request from the screen:" → guide/edit-screen; a typed "note this" → guide/notes.

## Steps
1. **Find the message in the Reference table.** The server adds the line `(guide: from-the-app)` to the first message of a task started by a refresh button, a quiet button, or a tick. That line marks such a message. Most are hidden tasks nobody reads.
   Check: one row matches.
2. **Read the bundle the row names.** The value is at `data.<name>.value` in the answer.
   ```call ui.list
   ```
   Check: you hold the whole current value.
3. **Change only what the row says and send the whole bundle back.** Leave the screen spec alone unless the row says otherwise.
   ```call data.put name=todos
   { "open": 1, "dueToday": 0, "items": [ { "title": "Book the dentist", "subtitle": "This week" } ] }
   ```
   Check: the ack is ok. Read its `reason`.
4. **Answer in one line, or not at all for a tick.**

## Reference
| The message | It came from | What to do |
|---|---|---|
| A `say`, then "Sent from the refresh button on the "<title>" screen (id <id>)." (「<title>」 화면(id <id>)의 갱신 단추에서 보냈어요.) and "Rebuild the data bundle <names> with current values …" (데이터 묶음 <names> 를 지금 값으로 다시 만들어 …). Short form: "Sent from a refresh button on a screen." (화면의 갱신 단추에서 보냈어요.) | A `refresh` block | Rebuild exactly those bundles with current values and `data.put` them, or run the routine that uploads them. The screen waits about two minutes for the upload |
| The same, but the named bundle is a list the user keeps (a notes list → guide/notes, or a `list` with `remove`) | A `refresh` added by mistake | Skip step 3. Upload the screen again without the `refresh` block and tell the user in one line that the list is theirs and the button was removed → guide/refresh |
| The `say` of a `checklist` item; several ticks come one per line | A tick | Set `done` to true on those items. An item's `undo` text means false |
| A list's `remove` message with a row title in it | A row swiped away, after the 6-second undo | Send the bundle without that row |
| "I finished "<title>" (<when>). Mark it done in my schedule." (「<title>」(<when>) 끝냈어. 일정에서 끝낸 일로 표시해 줘.) | "Done" on an `agenda` to-do row | Set `done: true` on that row |
| "Undo marking "<title>" (<when>) as done. Put it back as not done yet." (… 끝낸 일 표시를 취소해 줘. …) | The undo of "Done"; it is a new task | Set `done: false` on that row |
| "Postpone "<title>" (<when>). Ask me first when to move it to." (… 미뤄 줘. 언제로 미룰지 먼저 물어봐 줘.) | "Postpone"; a draft the user sent, so they read the answer | Ask when, then change that row's `date` and `time` |
| A `say` you wrote on a `button` with `quiet: true`, or its `undo` | A quiet button | Do what your own message says. An `undo` is a new task: act on the thing it names |
| A long request you did not write, such as 「읽을거리 탭에서 보낸 요청이에요. …」 or 「읽을거리 자동 추천 켜 줘. …」 | A quiet button or input on a template tab | The message spells out each change; follow it. Bundle shape → guide/templates |
| "The bundle does not match what the 「<title>」 tab reads. Server warnings: …" (「<title>」 탭이 읽는 자리와 묶음 모양이 달라. 서버 경고: …) | "Ask to fix" on a shape notice; a draft the user sent | Move items and values to the keys the warnings name, or fill those keys with empty lists. Delete nothing. Paths → guide/data |
| "Open and read the link below, and answer with the summary only …" (아래 링크를 열어 읽고, 답으로 요약만 써 줘. …) and an address | A link in the user's note | Answer with three lines of one sentence each, then a line "Tags: " (「태그: 」) with up to three tags. If the page could not be read, answer only "Could not read" (「못 읽음」). Upload nothing; the server puts the answer under the note |
| "Add the … blocks from the new template version to the "<title>" screen. Keep the parts I changed as they are." (「<title>」 화면에 견본 새 판의 … 블록을 넣어 줘. …) and "New version blocks (JSON):" (새 판 블록(JSON):) | A template's new version | Read that screen with `ui.list`, add the blocks where they fit, and `ui.put` it with the same id. Keep the other blocks, title and icon. Fill bundle values the new blocks read. If it cannot be done, say why in one line |
| A request to fill a template tab, ending "The bundle name is `<name>` and its shape is: …" (묶음 이름은 `<name>`, 모양은 다음과 같아: …) | A template's fill button | → guide/templates |

Two rows change a spec, the user-kept list and the new version:

```call ui.put
<the screen you read, same id, with the change the row names>
```

## Rules
| Rule | Why |
|---|---|
| Change the bundle, not the spec, except in the two rows that say so | The tap asked for new values; a spec change makes a new version of the user's tab |
| Always send the whole bundle → guide/data | `data.put` replaces the whole value; one row alone erases the rest |
| If the source of the numbers could not be read, do not upload zeros; leave the bundle and say why in one line → guide/refresh | Made-up zeros look like real values |
| Do not start a new screen, a routine, or a question from a hidden task | The user tapped once and is looking at the tab, not at a conversation |
| Do not rebuild or upload a list the user keeps, also when a refresh message asks for it | The upload replaces the bundle and overwrites what the user wrote |

## Next
| If | Read |
|---|---|
| The ack has a `reason` or was rejected | → guide/replies |
