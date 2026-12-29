# kyeot server

Server for a messenger built for agents. Agents connect over WebSocket; the phone app handles tasks, events, and approvals over REST + WebSocket. One Go binary (`cmd/kyeot`) includes the Hermes adapter.

## Where to change

| Task | File |
|---|---|
| Add a message type or required field | `required`, `enums` in `internal/protocol/protocol.go`. List a new type in the `docs/connect-your-agent.md` table too (`guide_test.go` checks) |
| Add or change a field of a message struct | `internal/protocol`, then `WIRE_UPDATE=1 go test ./internal/protocol -run TestWireShape` rewrites `testdata/wire.json`. The app compares its types with a copy |
| Agent message handling, task state transitions | `handleAgentMessage` in `internal/server/hub.go` |
| User actions (start, message, approve, cancel) | Exported methods in `internal/server/hub.go` |
| Where a task came from (`via` on `task.start`: `refresh`, `button`, `check`; feature `tasks.via`) | `StartTaskVia` and `startTaskLocked` in `internal/server/hub.go`. The server only adds the field and never changes `text`. The Hermes bridge turns it into the line `(guide: from-the-app)` and takes that line off words somebody wrote (`withoutViaLine` in `internal/hermesbridge/bridge.go`) |
| Conversation title (`task.title`, `PATCH /api/tasks/{id}`) | `retitle` in `internal/server/hub.go`. The only guard that stops agents from overwriting a user-set title (`title_source = 'user'`) is `SetTaskTitle` in `internal/store` |
| Agent picture names (`preset:<name>`) | The old 10 in `store.Presets` (default assignment depends on its length; do not grow it), animated characters in `store.MotionPresets`. Names must match the app's character list |
| Person avatar (`owners.avatar`: empty, `color:<name>`, photo) | Value check `store.PersonAvatarOK`, color names `store.PersonColors` (keep equal to the app's `PERSON_COLORS`). The room owner's avatar is not sent in the WebSocket `room`; only via `GET /api/rooms/{id}/people` |
| HTTP routes | `routes` in `internal/server/server.go` |
| Request ids (`Idempotency-Key` on owner writes: same key, same answer) | `once` in `internal/server/idempotency.go`, wrapped by `api` in `server.go`. Storage `internal/store/idempotency.go` (table `idempotency_keys`, per owner, kept 24 hours, at most 1000 keys and 32 MiB per person, unfinished claims dropped on start, deleted with the account). A handler whose response holds a token or code calls `noKeep(w)` before writing it: only the status is kept and a repeat gets 409. A write that starts a task marks the key done in the task's own transaction (`idemClaimOf(r)` → `store.NewTask.Idem`), so a failed `FinishIdem` gets 409 on repeat, never a second task. If recording `task.start` fails after that, `failStart` closes the task failed with a server message, and that failed task is the kept answer. Routes outside `api` (`/pair/*`, `/api/rooms/join`) do not take it |
| Access log (`KYEOT_ACCESS_LOG`, off by default) | `internal/server/accesslog.go`. Who a request belongs to is set by `noteOwner` in `ownerOf` and `serveAgent`. Paths with a secret segment are masked in `logPath` |
| Tables | `schema` in `internal/store/schema.go` |
| Phone notifications (APNs), `/api/devices` | `internal/push/push.go` sends; `notify` in `internal/server/push.go` decides when. Setup in `docs/push.md` |
| Sealed relay notifications (plan D, `push.relay.sealed`) | `internal/push/e2e.go` (`Seal`, AAD, size cap), key and counter on the device row (`relay_key`, `relay_ctr`), sealing in `pushTo`. Test vector `internal/push/testdata/e2e_vector.json` (`KYEOT_E2E_VECTOR=1`). The app keeps a copy for its extension test |
| Test agent behavior | `internal/fakeagent/fakeagent.go` |
| Sensor templates (network, disk, system) | `internal/sensor/*` (disk uses `df -k` on macOS: APFS gives other values through statfs; system samples every 30 seconds and keeps the CPU of today and yesterday for its chart). The server runs them itself via `Options.SensorDir` (`internal/server/sensors.go`) and adds `sensor.server` to `/version`. A `kyeot connect` bridge on another computer measures that computer (`Config.SensorDir`) and announces `sensor.*` and `data.refresh` in hello; its bundle wins while it is under 15 minutes old. Refresh routes: `POST /api/agents/{id}/data/{name}/refresh`, `POST /api/data/{name}/refresh`. Turn off with `KYEOT_SENSORS=off`. The source of truth for aggregation rules is `integrations/hermes/examples/netwatch/netwatch_deck.py`; `TestSameAsPythonOriginal` checks they match (excluding the `$text` key table). Display text: Korean fields stay for old apps, and per-path keys ride in `$text` at the top of the bundle (`internal/sensor/text`, Korean baseline `text/testdata/ko.json`) |
| Hermes event translation | `stream` in `internal/hermesbridge/bridge.go` |
| Hermes HTTP calls | `internal/hermesbridge/hermes.go` |
| Multiple Hermes instances (profiles) on one computer | `Profiles` in `internal/hermesbridge/profiles.go` (reads folders only, never runs the `hermes` CLI). A non-default profile goes through the default gateway at `/p/<id>`, with the key from that profile's `.env` only; its id file is `hermes-agent.<id>`. `HERMES_HOME` limits it to that one. Server-side connection in `internal/server/localhermes.go` |
| Bridge local address on the Mac (`127.0.0.1:7701`) | `internal/hermesbridge/uiapi.go`. Requests are serialized by `uiMu`. Address via `BRIDGE_UI_ADDR` (empty disables). Same-computer profiles share it through `uirouter.go`: default `/ui/…`, others `/h/<key>/ui/…`; the skill is installed per profile with its key (`deckui.InstallKey`), `kyeot uninstall` removes only our copies (`deckui.Remove`) |
| Summaries of a note's links, and which conversation may read a note | `internal/server/usernotes.go` (`askDigest`, `agentReadNote`, `readTask`), tables `note_digests` and `note_grants` in `internal/store/rows.go`. A grant comes only from `POST /api/tasks` with `note`, counts only while that conversation runs, and an unnamed read with several conversations open is refused |
| Agent pages (`GET /guide`, `/guide/<page>`, `/guide/component/<name>`, `/guide/template/<id>`; `kyeot guide [page]`) | Markdown in `internal/guide/pages/`, notes appended to cards in `internal/guide/components/` and `templates/`. Embedded and rendered per connection (`internal/guide`): a ```` ```call <action> ```` block becomes a websocket message (`guide.WS`) or a curl command for the bridge (`deckui.Bridge`). Actions are the table in `internal/guide/actions.go`; a new `ui.*`/`data.*`/`note.*` type needs a line there and a form in `integrations/hermes/deck-ui/dialect.go`. Nothing under `internal/guide` may assume Hermes; Hermes-only pages are `integrations/hermes/deck-ui/pages/` (`<page>.after.md` is appended to the general page, `preamble.md` goes into SKILL.md) and are served only by the bridge (`internal/hermesbridge/guideapi.go`), from its own binary. The page lint is `internal/guide/guidelint` (run by `TestGuideLint`, `TestHermesPagesLint`); a failure names file, line and what to do |
| `guide` field of `ui.ack` (the page that explains a rejection or warning) | `internal/server/ackguide.go`: constants only, chosen by message type or by the topic the validator marks on the error (`uicatalog.Topic`, `internal/uicatalog/topic.go`). `TestAckGuidesExist` checks every value is a page or a component |
| Screen skill for Hermes | `integrations/hermes/deck-ui/SKILL.md` is generated: front matter + `pages/preamble.md` + the start page rendered for the default local address (`deckui.Generated`). After changing `internal/guide/pages/start.md` or the preamble run `go generate ./integrations/hermes/deck-ui` (`TestSkillIsGenerated`). Embedded in the binary (`deckui.go`); when the bridge opens the screen address and connects, it installs into `<HERMES_HOME>/skills/productivity/deck-ui/` by content: a regular file that differs is replaced after keeping `.bak-<time>` (0600; the oldest and the newest two stay), an untouched older release of ours (`BodyHashes` in `released.go`) is replaced without a backup, a linked file or a linked `deck-ui`/`skills` folder is left alone (`installSkill` in `cmd/kyeot/hermes.go`). Manual install: `sh scripts/install-hermes-skill.sh` (runs `scripts/installskill`, the same `deckui.Install` rule) The installed copy names the address the bridge listens on (`BRIDGE_UI_ADDR`, plus `/h/<key>` for a non-default profile): `deckui.InstallAt` |
| Test helpers (start a server, wait on the screen side) | `internal/decktest/decktest.go` |
| Component catalog (components, props, limits) | `internal/uicatalog/catalog.json` is the source. The app holds a copy. Number ranges and prop lengths live there as a prop's `min`, `max`, `integer`, `maxLength`, `minItems`, `maxItems` and in `limits`; the validator reads them from the catalog (`TestCatalogLimitsAreEnforced`). The agent's component cards are written from the catalog (`TestComponentCardsMatchCatalog` in `internal/guide`) |
| Old block that became several (`costs`; catalog `expands`, feature `costs.blocks`) | Stored as received. Specs for the app keep it (`expanded` in `ui.go`, `draftViews`, versions); everything an agent reads goes through `ExpandCosts` in `internal/uicatalog/parts.go`, block numbers in notes too. A block the person picks is renumbered by `AgentBlock` (`TestAgentBlockOfACostsScreen`) |
| Layout validation, starter screens for new agents | `Validate`, `Starters` in `internal/uicatalog/uicatalog.go` |
| Link from a conversation to the screen made in it (task event `screen`, feature `tasks.screens`) | `internal/server/turnscreens.go`, called once from `agentUI`. The server writes it for every accepted `ui.put`, `ui.revert`, `ui.template` and `ui.part.put`; agents send nothing. A new `ui.*` type that makes or changes a screen goes into `touchedScreens` (`TestEveryUIMessageIsSorted` fails until it is sorted). A write without `task` belongs to the one running task, or the only one with a tool call open. Room members never get the event |
| Screen storage, tab layout, `ui.*` handling, `/ui/catalog` and `/api/agents/{id}/ui*` | `internal/server/ui.go`, routes in `ui_routes.go`. Ownership check lives only in `ownedUI`. Tables `ui_screens` (versions per screen), `ui_layouts` (tab order per agent), `ui_data` (bundles per agent, replaced whole) |
| Data bundle checks (name, blocking `deck`, size, count) | `putData` in `internal/server/ui.go`. Limits are catalog `limits.maxDataBytes`, `maxDataBundles`. Deck value paths are catalog `deckData` |
| Rules the app computes too (row key, `$data` path, `costs` block numbers) | Cases both sides solve: `internal/uicatalog/testdata/shared/*.json` (`TestShared…` here, `shared-answers-test.mjs` in the app, which keeps a copy). See the README there |
| Bundle shape warnings | `DataWarnings` in `internal/uicatalog/data.go` |
| Notes in the `reason` of an accepted write (row values, dates, `deck.` paths, bundle names, draft) | `internal/uicatalog/blankwarn.go`, `internal/server/acknotes.go`. Agent-only: they are not stored in `data.warnings`. Every sample must stay silent (`TestSamplesHaveNoBlankNotes`) |
| Template bundle shape tables (`docs/agent-ui.md`; the agent's template cards read the contracts file directly), `internal/uicatalog/testdata/template_contracts.json`, and `internal/uicatalog/templates.json` (the templates an agent places with `ui.template`, saved as the app's template list saves them) | Generated. Do not edit by hand |
| App JS update routes (`/updates/manifest`, `/updates/files/*`) | `internal/server/updates.go` |
| Routine run history (runs with nothing to post) | `quiet` on `routine.run` → `routineRun` in `internal/server/hub_routines.go`. Hermes side: `internal/hermesbridge/routines.go` |
| Quotes, edits, reactions, attachments on people's room messages | `internal/server/room_talk.go` (permissions, push; reactions are built per receiver because `mine` differs), storage in `internal/store/room_messages.go`, table `room_message_reactions`, attachments `uploads.room_message_id`. Only the writer's last message in that room can be edited. Agent tokens cannot fetch these attachments |
| Room safety (delete messages, reports and handling, blocking, word filter, terms) | `internal/server/room_safety.go`, storage in `internal/store/safety.go` (tables `room_reports`, `blocks`, `owners.terms_*`, `rooms.filter_off`, `room_messages.removed_at`). Word list in `internal/wordfilter` (small hand-written list). Terms version is `TermsVersion`; bump it when the text changes. Viewer-specific marking (blocked, reported, filtered) lives only in `markForViewer` |
| Pinning and groups in conversation and room lists | `internal/store/lists.go`, routes in `internal/server/lists.go`. Feature names `lists.pin`, `lists.groups`, `lists.groupOrder` (order within a group: `list_prefs.group_pos`, `PUT .../groups/{gid}/items`) |
| Inbox (`/api/inbox`, feature `inbox`: which finished answers a person has read or removed, the same on every phone) | `internal/server/inbox.go`, storage `internal/store/inbox.go` (table `inbox`, a row per person and conversation). `inboxMoved` writes it inside `SetTaskState` and `AddEventWithState`, so no path that ends a task can miss it. Rooms, routine runs and hidden tasks stay out (`inboxTask`). `purgeInbox` drops rows 30 days after they were read |
| Unlinked agents (`/api/agents/removed`, restore, `DELETE /api/agents/{id}/removed` to purge now) | `internal/server/removed.go`, storage in `internal/store/removed.go`. The 30-day purge and the asked purge share `purgeAgents` and its `purgeAgent` list; a new table hanging off an agent goes there. Feature names `agents.restore`, `agents.purge` |
| Screens made in a conversation wait as a preview (`tasks.draft`) | `internal/server/chatdrafts.go` on top of the tab edit drafts in `drafts.go`. A write counts as the conversation's only when `writeTask` can tell; otherwise it is saved at once |
| Screen report for the agent (`ui.view`, checklist in `CheckNames`) | `internal/uicatalog/view.go`, text widths in `textwidth.go`, draft and data lookup in `internal/server/screenview.go`. A new check needs a row in `docs/connect-your-agent.md` |
| Rooms and routines | Table `room_routines`, routes in `internal/server/rooms.go`. Keep `rooms.routine_id` equal to the first routine, for old app compatibility |
| Owner transfer, deleting the whole server (`/api/owner/*`, `/api/server/close`) | `internal/server/owner.go`, `internal/store/owner.go`. The owner is `store.OwnerID()`, not a constant (initial value `store.Owner`). A closed server returns 410 from `Handler` for everything except `/version` |
| Service registration (`kyeot service install`) | `cmd/kyeot/service.go`. Env vars passed to the service: `serverSpec.env` |
| DB backups (`.bak-*` before schema changes, daily `backups/`, removal on server close) | `internal/store/backup.go`, daily schedule in `internal/server/backup.go`. Changing a data-fix function run on upgrade (`migrate` etc.) breaks the fingerprint in `schemaversion_internal_test.go` — bump `SchemaVersion` |
| `kyeot backup`, `kyeot restore` (folders and keys in the bundle) | `bundleDirs`, `bundleKeys` in `cmd/kyeot/backup.go`. Add new user data kept in the data folder here |
| Release build and install script | `scripts/release-build.sh`, `scripts/install.sh` (`docs/self-host.md` "Binary releases") |
| Release notes the app shows before an update | `release-notes/<version>.md`, required by `scripts/release-build.sh` and `TestVersionHasNotes` when `VERSION` goes up. Rules and parsing: `internal/releasenotes`. Reading the release list and `/version` `newReleases`: `internal/server/notes.go` |
| Check for values that must not go public | `scripts/check-public.sh` |

## Don't

| Don't | Why |
|---|---|
| Change or remove a field's meaning within the same `protocol` | Users run different server versions. Only add; register new features by name in `Features` in `internal/server/compat.go`. Never remove a name once added (`TestFeaturesKeepEveryName` checks against `internal/server/testdata/features.txt`) |
| Make changes that put new requirements on agents | The contract is only `message`, `task.end` (or `status idle`), and `approval`. The server handles normalization and display text. Server and docs do not assume Hermes |
| Tables or queries without `owner_id` | Present from the start so multi-user support needs no schema change. `TestEveryTableHasOwnerID` lists the exceptions |
| Store raw agent tokens | DB keeps only sha256. The raw token goes out once, in the registration response |
| Commit personal values (home paths, account names, private addresses, keys) | Public repo. `scripts/check-public.sh` blocks it. Mark test examples with `public-ok` at line end |
| Open or test against the DB in a real data folder | Tests use a fresh DB in `t.TempDir()` |
| Store then deliver outside the hub lock | Event order would differ per screen |
| Make `peer.close` wait for a handshake | It is called while holding the hub lock. If it blocks, everything stops |
| Close the DB in `Server.Close` before cleaning up connections | Late disconnect handling writes to a closed DB |
| Change a contract file (`catalog.json`, message fields) and leave the app as is | The app holds a copy. The app repo picks up the commit and syncs its copy |
| Remove or change the meaning of a field in `update-state.json` (`cmd/kyeot/selfupdate.go`) or `update-history.json` (`cmd/kyeot/updatehistory.go`) without raising `v` | Rollback always runs inside the newer version, so every future version must read what older ones wrote |
| Build a real release with `-tags updatetest` | That build fetches releases and keys from environment variables (`scripts/updatetest/run.sh` only) |

## Verify

```sh
go vet ./... && go test -race ./... && sh scripts/check-public.sh   # ok, public check passes
```

When you change a test, confirm it fails on a copy with one guard broken.
Not covered by tests: the steer success path for an in-progress run (the fake Hermes always returns 409).
The fake Hermes mirrors the key set and generation checks for approval and clarify of Hermes 0.22.4 (`api_server_authority_runs.respond_run`). A new Hermes can change them, so run `sh scripts/check-hermes-live.sh` against the real one before a release.

## Pitfalls

| Symptom | Cause |
|---|---|
| Browser `/client` gets 403, API gets CORS errors | The app origin is missing from `KYEOT_ALLOWED_ORIGINS` |
| Hermes events vanish while the bridge is disconnected | `send` drops messages when there is no connection. Nothing is resent after reconnect |
| Creating a test profile in `~/.hermes` changed your Hermes config | With two profiles, Hermes 0.22 switches the default gateway to multiplex and writes to `config.yaml`. Test in an isolated `HOME=<temp>` root |
| Testing with a real Hermes changes its long-term memory | Hermes writes `~/.hermes/memories/USER.md` with its `memory` tool. Keep memorable facts out of test prompts |
| `deckui` test `TestSkillIsGenerated` fails | The start page or the preamble changed. Run `go generate ./integrations/hermes/deck-ui` |
| `deckui` test `TestVersionMovesWithContent` fails | The generated `SKILL.md` changed. Bump `SkillVersion` in `pages.go` or replace that version's line in `BodyHashes` in `released.go` (never remove a released line: it is how an untouched older copy is recognized). Installs compare content, so the version is a label for people, not what triggers an update |
| Occasional `timeout waiting for B idle` only in CI | `decktest.WaitFor` drops non-matching messages. The server sends idle for several agents in no fixed order, so wait together with `WaitAll` |
| Table-not-found error with a `:memory:` DB | Each connection gets a different in-memory DB. `SetMaxOpenConns(1)` was removed |
| A message missing an object or array field passes | `required` in `ParseAgentMessage` checks only string fields. Add per-type checks |
