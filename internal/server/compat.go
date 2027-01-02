package server

// App/server version matching. Old apps are always accepted; new features are announced by name (Features).
//
// Raise Protocol only for breaking changes (ones old apps can no longer connect through). Within one Protocol,
// only add fields and never change meaning. A new feature adds one name to Features,
// and the app draws that feature's button only when the name is present.
const (
	Protocol          = 1
	MinClientProtocol = 1 // older apps get "please update the app"
)

// Features is what this server can do. Names are never removed (old apps look for them).
var Features = []string{
	"model.check",
	"rooms.share",     // room invite code and participants
	"users",           // account invites and user management
	"search.block",    // search screen part
	"service",         // kyeot service install
	"refresh.block",   // refresh screen part
	"routines.run",    // POST /api/agents/{id}/routines/{routine}/run (the agent must also announce it in hello)
	"routines.manage", // create, toggle, delete routines; 409 if the agent declared features in hello without routines.manage
	"sensor.network",  // network sensor template, refresh with data only, POST /api/agents/{id}/data/{name}/refresh (the agent must also announce sensor.network and data.refresh in hello)
	"sensor.disk",     // disk sensor template (disk bundle). Refreshes the same way as sensor.network
	"sensor.system",   // system sensor (system bundle: CPU, memory, swap, battery). Refreshes the same way as sensor.network
	// "sensor.server" is added to /version only while sensors run (sensors.go). The server measures directly and fills and refreshes without an agent
	// "sensor.server.off" is added only when sensors are off (KYEOT_SENSORS=off). The app shows "off on this kyeot server"
	// "voice.off" is added only when no whisper model is set (POST /api/transcribe is 501). The app hides the mic
	// "server.update" is added when main supplies an Updater (selfupdate.go): /api/server/update. canUpdate and reason there say whether this computer can update itself
	// "server.update.info" comes with it: at, endAt, history (newest first, 5), lastDone and latestCheckedAt in /api/server/update
	// "push.relay" is added only when KYEOT_PUSH_RELAY is set (sensors.go features): /version also carries pushRelay, and POST /api/devices takes relay_grant
	// "push.relay.sealed" comes with it (plan D): POST /api/devices also takes relay_key, the phone's 32-byte key for that grant (base64url), and sends seal the text with it
	"server.name",          // GET /api/me serverName (owner sets with PUT /api/server/name, ws "server" on change), suggestedName for the owner on their own computer while unnamed
	"data.warnings",        // bundle warnings: paths and reasons that disagree with the design's $data slots (data.<name>.warnings in the ui response)
	"rooms.question",       // task.question in the room post list (original first user message). Routine description tied to the room question background
	"hermes.profiles",      // profiles list of /api/local-hermes, POST /api/local-hermes/connect {profile}
	"avatars.motion",       // accepts animated characters as the picture (preset:<iconDrafts G kind>)
	"routines.history",     // GET /api/agents/{id}/routines/{routine}/history. History of routine.run quiet runs (runs with nothing to send)
	"rooms.reply",          // quoteId of a room human post with ask:false (same-room posts only), RoomMessage.quote
	"rooms.edit",           // PATCH /api/rooms/{id}/messages/{mid}. Only my last human post, RoomMessage.edited
	"rooms.react",          // POST /api/rooms/{id}/messages/{mid}/reactions, RoomMessage.reactions
	"rooms.files",          // attachments of a room human post with ask:false, RoomMessage.attachments
	"costs.routines",       // report period.byRoutine (amount per routine, gone), routine.monthCost, monthRuns
	"lists.pin",            // pin conversations and rooms: PATCH /api/lists/{tasks|rooms}/items/{id} {pinned}, PUT .../pins {ids}, pinned in the list
	"lists.groups",         // conversation and room groups: /api/lists/{tasks|rooms}/groups, items {groupId}, groupId in the list
	"lists.groupOrder",     // PUT /api/lists/{tasks|rooms}/groups/{gid}/items {ids}: put items in that group in that order, groupPos in items
	"owner.handover",       // GET /api/owner/leave, POST /api/owner/handover {heirId, confirm}, handoverFrom and host in /api/me, POST /api/me/handover-seen
	"ui.parts",             // composed parts: ui.part.put and remove, use in a screen (the server expands it, the app gets only base parts), /api/agents/{id}/ui/parts
	"ui.templatePlace",     // GET /ui/catalog templates [{id, title, about, bundle, sensor}]; agent ui.template {id, place, replace} adds a template as the app does (linked screens hidden, a copy id when the id is taken)
	"ui.tabReplace",        // ui.put replace (with place tab): a full tab bar swaps that tab off the tabs (not deleted); an agent ui.layout that drops a current tab is refused
	"ui.order",             // PUT /api/agents/{id}/ui/order {order}, order in the ui response (screen order outside tabs, deleted screens drop out)
	"ui.pin",               // PUT /api/agents/{id}/ui/pinned {pinned}, pinned in the ui response (any existing screen id, kept while it sits in the tabs or hidden; the app draws only the off-tab ones first, in pin order; order is kept, deleted screens drop out)
	"ui.home",              // PUT /api/agents/{id}/ui/home {home: {entries, removed}}, home in the ui response: the home the person arranged, top to bottom. An entry is {screen, cards: [{block, size: half|wide}]} or {section: rooms|latest}; removed lists the screens kept off it, any other screen is new. null is never arranged, and puts it back so. Deleted screens drop out
	"ui.homeSectionSize",   // a section entry of ui.home takes size: half|wide, like a card. Older servers drop it. A put without it clears it (the whole home is replaced)
	"server.id",            // serverId in /version, server in notification bodies. Made once on first start and never changed
	"server.close",         // POST /api/server/close {confirm}. After closing, 410 {closed:true} instead of /version, websocket server.closed and close code 4010
	"links.preview",        // GET /api/link-preview?url= {ok, reason | kind, title, description, site, author, image, favicon, at}, image via the signed /api/link-preview/image/{sha256} address
	"links.preview.cached", // GET /api/link-preview?url=&cached=1 — stored results only (expired included), {ok:false, reason:"not_cached"} if none. No outside access
	"rooms.delete",         // DELETE /api/rooms/{id}/messages/{mid}: the author deletes the row, the room owner leaves a "deleted post" slot (RoomMessage.removed owner). On websocket removed self the app drops the post
	"rooms.report",         // POST /api/rooms/{id}/reports {messageId|targetId, reason, note}, GET /api/reports, POST /api/reports/{id} {actions}, websocket room.report, notification room. RoomMessage.reported
	"rooms.block",          // GET /api/blocks, PUT and DELETE /api/blocks/{ownerId}. Per server, RoomMessage.blocked (the original is kept)
	"rooms.filter",         // hide banned words in rooms (on by default): PATCH /api/rooms/{id} {filter}, Room.filterOff, RoomMessage.filtered (not turned off for the author)
	"terms",                // POST /api/me/terms {version}, termsVersion and termsAgreed in /api/me. Without agreeing, no posting in shared rooms (403 terms_required)
	"agent.rename",         // PUT /api/agents/{id}/name {name}: owner renames an agent (same rules as create, 32 chars). Agent hello never overwrites it
	"tasks.quiet",          // POST /api/tasks {quiet:true}: a task no list, screen or push shows (task.start quiet for the agent). It surfaces if the agent asks for approval
	"tasks.via",            // POST /api/tasks {via:{kind:refresh|button|check, screen}}: the task came from a screen entry, not typed words. Tasks and the task.start event carry via {kind, screen, title}
	"data.marks",           // PUT /api/agents/{id}/ui/data/{name}/marks {key, to, among}: the owner moves a row (by link address, else title:<title>) to the front of sibling list to, or drops it (to ""), without the agent; to null forgets it. Kept apart from the bundle and laid over it, so the agent's later puts keep it, even a put built from a copy read before the move
	"data.notes",           // list.notes: the owner keeps notes in that list without the agent. PUT .../ui/data/{name}/rows {list, key, text} types (key note:<id>), edits or deletes (text null) a row, PUT .../remind {list, key, at}, POST .../digest {list, key, lang}, PATCH .../notes {list, by, up, find, digest}. Rows carry own, the bundle carries notes. Pushes of kind note.remind and the client message note.remind carry the row's ref
	"tasks.get",            // GET /api/tasks/{id}: one task with its state, quiet ones included (they get no websocket task update)
	"ui.chat",              // a hidden conversation tied to each agent screen: GET /api/agents/{id}/ui/chats [{screen, task}], POST /api/agents/{id}/ui/screens/{sid}/chat {text, about, lang} (first send starts it; about is the pressed entry's request, sent to the agent with the text). Its events reach the owner's websocket, never the lists; approvals stay in it and still push (screen in the push body). Deleting the screen deletes it
	"people.avatar",        // person picture: PATCH /api/me {avatar: ""|color:<name>|photo}, avatar of Me, Member, Invitee, GET /api/rooms/{id}/people {owner, members}
	"agents.restore",       // GET /api/agents/removed [{agent fields, removedAt, purgeAt, tasks, local}], POST /api/agents/{id}/restore {agent, local | code, expiresAt}. Kept 30 days after unlink, then purged
	"agents.purge",         // DELETE /api/agents/{id}/removed: deletes an unlinked agent of the requester now instead of after 30 days. 204, 404 if not that owner's unlinked agent
	"agenda.block",         // agenda screen part (schedule: week strip that folds out to a month, rows by day) and the schedule template
	"ui.pickHidden",        // PUT /api/agents/{id}/ui/pick-hidden {slot, hidden}, pickHidden {slot: keys} in the ui response. Per agent, so every device of the owner sees the same chips
	"ui.hideWhenFilled",    // block props hideWhenFilled and showWhenFilled (a data path), button sentText. Older servers drop them, older apps ignore them
	"ui.titleStatus",       // list props emptyTitleOnly (an empty list draws only its title row) and titleStatus (short state text before the title row chevron). Older servers drop them, older apps draw emptyText and no state text
	"ui.fold",              // list prop fold (open, closed): a fold button on the title row, the state kept on the phone. Older servers refuse a screen that has it, older apps always draw the rows
	"ui.chartEmptyText",    // emptyText on spark, line and area (the line shown while the value or every series is still empty), spark label and unit from {$data}, the metric tracker template. Older apps show — and the no-data line
	"ui.chatBlock",         // POST /api/agents/{id}/ui/screens/{sid}/chat takes block {index, type, label}: the block the person picked on the screen, told to the agent with the text. Older servers drop it
	"ui.chatDraft",         // chat takes draft: true; then what the agent writes for that screen (its put, revert and the bundles it reads) waits in a draft, shown in ui drafts, until POST …/screens/{sid}/draft/save or …/draft/discard ({stop} cancels the chat first). Older servers save at once
	"ui.view",              // an agent may ask how a screen looks to the person: text, presses, a checklist
	"tasks.draft",          // POST /api/tasks, /api/tasks/{id}/messages and /api/rooms/{id}/messages take draft: true; then a screen the agent puts, reverts or places in that conversation waits in ui drafts (a new one too, no tab, no version) until …/draft/save, which puts a new one on the tab bar if it has room. The task event "screen" carries draft: open|saved and hidden. Dropped after 30 days or with the conversation. Older servers save at once
	"uploads.delete",       // DELETE /api/uploads/{id}: the uploader drops an attachment not yet sent (204, 404 if sent, gone or not theirs). Frees the unsent quota at once
	"ui.template",          // screen spec template: the app template the screen came from. A put without it keeps the one the screen had (also in drafts). Older servers refuse the key
	"requests.idempotency", // Idempotency-Key on owner write requests (POST, PUT, PATCH, DELETE under /api): the same key from the same person within 24 hours gets the first response again (Idempotent-Replayed: true) instead of a second run. 409 while the first is still running, 422 for another method, path or body, 5xx is not kept
	"ui.chartFloor",        // line and area props floor ("auto": the y axis starts near the lowest value) and split (one small plot per line, each on its own axis). Older servers drop them, older apps draw one plot from 0
	"push.lang",            // POST /api/devices takes lang (ko, en): notifications the server words itself go to that phone in it. Absent or unknown is Korean
	"push.mute",            // GET /api/push/mutes {agents: {id: {off, kinds}}}, PUT /api/push/mutes/{agentId} {off, kinds: answer|approval|routine}: per person, every phone. Own agents and agents of rooms they are in. join and report pushes are never muted
	"approvals.refuse",     // a message from the task's owner answers its open approvals with their refusing option (not kind choice, not one without such an option): approval_result after user_message for the agent. Older servers leave them open, though the Hermes bridge refuses by itself (on a room member's message too)
	// netwatch flow.ranges: the network chart's 20 min, 1 hour, 6 hours and day buttons, each with an average head. The app draws them only when this is present
	"netwatch.ranges",
	"ui.toggle",     // POST /api/agents/{id}/ui/locked, …/ui/pinned, …/ui/hidden {id, on}: one screen on or off, so an old list on another device can't undo it. on for a missing screen is 400, hidden on for a tab is 400, no change is 204 and quiet. The whole-list PUTs stay
	"tasks.screens", // task event "screen" {id, title, icon, how: made|changed|kept}: the server writes it when the agent makes or changes a screen during that task, and only the owner gets it. Older apps skip the event
	// GET /guide, /guide/{page}, /guide/component/{name}, /guide/template/{id}: the agent pages as text/markdown, no token. ui.ack guide names the page to read
	// after a rejection or a note. task.start carries via (refresh, button, check) when the task was started from a screen entry (tasks.via); the text is never changed
	"guide",
	"notes.digests", // POST …/ui/data/{name}/digest takes url, one of the note's links; own.digests [{url, lines, tags, state: running|failed}] has one per link. own.digest stays the first link's
	"costs.blocks",  // screen blocks period and budget, deck.costs.picked.*, and catalog expands: a stored {type: costs} stays as it is for the app, which opens it, while agents read it opened. ui.chatBlock takes block.expanded: index counts the opened blocks
	"inbox",         // GET /api/inbox?limit=&before= {unread, read, next}: finished answers outside rooms and routines, per person, so every phone agrees. Unread ones all come on the first page, read ones by page, count is the agent messages since it was seen. POST /api/inbox/read {items: [{id, at}]} and DELETE /api/inbox/{id}?at= leave an answer newer than at. Websocket "inbox": read it again. Dropped 30 days after it was read
	"notes.ask",     // own.byAgent: the agent added it (note.add). POST /api/tasks takes note, a note's own.ref: the agent may read that one note whole (note.find ref) while it works in that conversation, with the list's find switch off too
	"read.marks",    // GET /api/read-marks {rooms: {id: at}, tasks: {id: at}}: how far this person has seen each, the same on every device. A room without a mark counts as seen when it was made or joined. POST /api/read-marks {items: [{kind: room|task, id, at}]} keeps the later time; ids that are not theirs are skipped. Websocket "read.marks" {items}: what moved, to that person's screens only. Task marks are dropped after 30 days
}
