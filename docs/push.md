# Phone notifications (APNs)

**English** · [한국어](push.ko.md)

The kyeot server can send notifications to an iPhone while the app is closed. It sends them when an agent finishes a task (success or failure) and when it asks for an approval or a choice. Routine run results work the same way; their notification shows the first line of the result. When a task or a routine run fails, the notification says only that it failed (with the routine's name); the reason is in the conversation it opens. A routine that keeps failing alerts once, when it goes from working (or its first run) to failing; the later failures are only stored, and the next alert comes after it has worked again. The server remembers this per routine, across restarts. An alert that no phone got (the send failed, no phone was registered, the app was open, or pushes were off) does not count, so the next failure alerts. This needs `ok: false`; a failure sent without it counts as a run that worked. A failure whose `at` is older than the latest run is not alerted, and an older run never changes what is remembered. A body that is plainly program output (a stack trace, `script failed`) from an agent that did not mark the failure is replaced by a fixed sentence too. While the app is open, the screen shows things right away, so nothing is sent. iOS drops the WebSocket when the app goes to the background, so the server treats "no connected app on that phone" as "the app is closed on that phone".

The server issues each phone a device id (128 random bits, 32 lowercase hex characters). In direct APNs mode, `POST /api/devices` without a valid `deviceId` gets the id that token already has for this account, or a new one if it has none. In relay mode the server registers a grant instead. Both modes return `200 {"deviceId": "…"}`. Repeated or concurrent registrations of one token or grant converge on one id. The app keeps it on that phone only (not in backups), sends it back as `deviceId` on every later registration, and sends it as the `X-Kyeot-Device` header when it opens a screen connection. Each server issues its own id, so servers cannot match ids to tell that the same phone is linked to all of them. The server then skips only the phone with that id, and the owner's other phones still get the push. A header that is not 32 lowercase hex characters is ignored. Device ids are matched only within one account: the same id under another account is a different device, and it never blocks a registration. When the app registers again with its `deviceId`, the server keeps the id and updates that device's row. A new APNs token is stored in direct mode, and a grant is stored in relay mode.

A connection with no header still silences all of that owner's phones: a web tab, a phone that has not registered with this server yet (no notification permission, or the first registration has not finished), or an older app cannot say which phone it is. An older app never reads the id it was issued, so an open app on another phone never silences it.

A task's notifications share an APNs `apns-collapse-id`, so the end notice replaces the approval notice still on the lock screen. In direct mode the id is the hex SHA-256 of the server id, a zero byte, and the task id. The relay builds its own collapse id using the server and task IDs. Task ids are unique only within one server, and a phone can be linked to several. A second approval in the same task also replaces the first on the lock screen; the approvals screen in the app still lists both. Room report and join request notices have no collapse id. A join request carries `kind: "join"` in its data, and tapping it opens the notifications screen where requests are answered. In direct mode an approval with no question says 「확인이 필요해요」, and a finished task with no reply says 「답이 도착했어요」. The relay prepares fixed text for each notification kind in the app's language. For the text the server words itself (a failed routine or task, the stand-ins for empty text, room reports, join requests), the app sends `lang` (`ko` or `en`) with `POST /api/devices`, and the server keeps it per phone and writes in that language. The app registers again when it opens, so a changed language follows. Without `lang` (an older app), or with another value, the text is Korean. Text an agent or a person wrote is never translated. Servers with this list `push.lang` in features.

Notifications go through Apple's Apple Push Notification service (APNs). A server can request notifications through a relay or use an Apple Developer Program push key directly. A relay-enabled app build registers with its configured relay. A build for direct APNs registers with its own compatible Kyeot server.

## Muting an agent

A person can turn off pushes from one agent, or only some kinds: `answer` (task done or failed), `approval` and `routine` (routine result, failed or not). `PUT /api/push/mutes/{agentId}` takes `{"off": bool, "kinds": [...]}`; `off` silences the agent whatever `kinds` holds, so turning it back on restores the kinds. `GET /api/push/mutes` returns `{"agents": {"<id>": {"off", "kinds"}}}` for agents with something off. The choice is stored per person on the server and applies to every phone of theirs. It covers their own agents and the agents of rooms they are a member of. Join requests and reports are never muted. Servers with this list `push.mute` in features.

## Relay setup

The relay holds an APNs key for the app's bundle ID and delivers notifications on behalf of Kyeot servers. The app must be built with notifications enabled and configured for this same relay address.

Set `KYEOT_PUSH_RELAY` in the server environment to the relay's HTTPS base URL. To keep that setting in a registered service, set it before running `kyeot service install`. Restart the server. A relay-enabled server advertises `push.relay` in the `features` list and its address in the `pushRelay` field of `GET /version`. The app only requests a grant when the advertised and built-in relay addresses match.

Existing APNs key settings take precedence. With no direct APNs settings, an unset relay URL, `KYEOT_PUSH_RELAY=off`, or an invalid relay URL leaves notifications off. The server's other functions continue as usual.

The app asks for notification permission, registers its APNs token with the relay, and confirms receipt of a verification push. It obtains a separate grant (permission to send to this phone) for each Kyeot server. The relay gives the server's grant to the app, which registers it with that server through `POST /api/devices`. The request contains `relay_grant` and `lang`, and can include its previous `deviceId`. The server returns its `deviceId` and uses it for open-phone suppression. The server stores the grant rather than the phone's APNs token.

The server sends only the notification kind and the IDs needed to open the right screen. The relay decides the displayed text and calls Apple. The app can revoke a grant through the relay and asks the Kyeot server to remove it through `DELETE /api/devices/relay/{grantId}`. The grant ID is the 22-character ID within the grant, without its secret. If the relay returns 401 or 410 during a send, the server removes the unusable registration. Rate limiting (429) and temporary relay errors leave the grant registered. Notification delivery failures do not block agent tasks or the phone's live connection.

A self-hosted relay needs an APNs key for the bundle ID of your own signed app build. The address must be the same in both that build and the Kyeot server.

## Direct APNs setup

On the Apple Developer site, go to Certificates, Identifiers & Profiles, then Keys. Create a new key and check Apple Push Notifications service (APNs). The downloaded `AuthKey_<KeyID>.p8` can be downloaded only once, so do not lose it. The key ID is on the key detail screen, and the team ID is on the Membership screen. If the bundle ID is not `app.kyeot`, note that value too.

Put the key file in the config folder on the server Mac and make it readable only by you.

```sh
mkdir -p ~/.config/kyeot
mv ~/Downloads/AuthKey_*.p8 ~/.config/kyeot/apns.p8
chmod 600 ~/.config/kyeot/apns.p8
```

Write the key ID and team ID in `~/.config/kyeot/apns.env`. Set this file's permission to 600 too.

```sh
cat > ~/.config/kyeot/apns.env <<'EOF'
KYEOT_APNS_KEY_ID=ABCDE12345
KYEOT_APNS_TEAM_ID=FGHIJ67890
# Only when the bundle ID is different
# KYEOT_APNS_TOPIC=app.kyeot
EOF
chmod 600 ~/.config/kyeot/apns.env
```

`kyeot` does not read these two files by itself. When starting it, pass `KYEOT_APNS_KEY` (path to the key file), `KYEOT_APNS_KEY_ID`, and `KYEOT_APNS_TEAM_ID` as environment variables. All three must be present to turn it on; if only some are present, it logs what is missing on a `push off:` line. `kyeot service install` writes these variables from the current shell into the service file, so registering once as below is enough.

```sh
set -a; . ~/.config/kyeot/apns.env; set +a
KYEOT_APNS_KEY=~/.config/kyeot/apns.p8 kyeot service install
```

Restart the server. If the log shows a `push on: APNs (topic …)` line, it worked. If the key file cannot be read or has the wrong format, a line starting with `push off:` appears, and the server keeps running without notifications. The key contents and the signed token are never logged, and only the first 8 characters of a device token are logged.

```sh
launchctl kickstart -k gui/$(id -u)/app.kyeot.server
```

## APNs server per device in direct mode

Development builds installed directly from Xcode must receive from the sandbox server, and TestFlight or App Store builds from the production server. The app reports which one with `env` when it registers the device, and the server picks based on the value stored per device. If APNs answers 410 or `Unregistered`, the server deletes that device. When the app opens again, it registers again. `BadDeviceToken` is also returned when the wrong environment was chosen, so the server tries once more with the other environment and deletes the device only if that also returns the same answer. If it goes through there, the notification was delivered, and it reports `ErrWrongEnv`.

Temporary errors are retried. For 429, 5xx, and network errors, it sends two more times after 0.5 seconds and 2 seconds. For a 403 saying the signing token (JWT) expired or is invalid (`ExpiredProviderToken`, `InvalidProviderToken`), it signs a new token and sends once more. The signing token is replaced every 50 minutes by wall-clock time. Time spent while the Mac sleeps counts as elapsed.

## App side

The app must be built with `KYEOT_PUSH=1` to ask for notification permission and register the device.

The separate switch exists because of free Apple IDs (Personal Team). To receive notifications, the app must include the `aps-environment` entitlement, but a free team cannot sign with it, so installation breaks entirely. And `expo-notifications` adds this entitlement just by being installed. So `app/app.config.js` removes the entitlement when the switch is off and adds the plugin when it is on. An app built with it off never calls notification code at all (`app/src/lib/push.ts`).

After joining, change `ios.appleTeamId` in `app/app.json` to the paid team ID and install like this. Builds installed from Xcode use the sandbox server.

```sh
KYEOT_PUSH=1 sh scripts/ios-install.sh
```

For builds shipped through TestFlight or the App Store, also set `KYEOT_PUSH_ENV=production`. Set `KYEOT_PUSH_RELAY` at app build time to select the relay-enabled mode. A relay-enabled build uses only this address to register its token, and skips servers that advertise no relay or a different address. With no relay address, a direct APNs build checks notification permission and hands the device token to `POST /api/devices` as before. Tapping a notification opens the target screen, including when the app was closed.

Check that the switch works with the prebuild output. When it is off, the command below prints 0.

```sh
cd app && npx expo prebuild -p ios && grep -c aps-environment ios/kyeot/kyeot.entitlements
```
