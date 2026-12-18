# netwatch

**English** · [한국어](README.ko.md)

The reference implementation of kyeot's network sensor. `netwatch.sh` measures this computer's network every 20 seconds and logs it: it pings the router (default gateway) and an outside host (1.1.1.1) and measures DNS response, and when the status turns abnormal it snapshots the routing table, arp, open sockets, and power state at that moment. `netwatch_deck.py` turns those logs into the `netwatch` bundle.

The kyeot server now does both itself (`internal/sensor/netwatch`) and uploads `netwatch` for the My computer template. These files stay as the original of the aggregation rules: `TestSameAsPythonOriginal` checks the Go port against `netwatch_deck.py`.

Do not run `netwatch_deck.py` as a Hermes routine or any other agent job. It would overwrite the bundle kyeot's sensor owns, and the `deck-ui` skill tells agents never to upload `netwatch`, `disk`, or `system`.

## Running the logger by hand

Only for working on the sensor rules, to get log files to compare with.

macOS:

```sh
install -m 755 netwatch.sh ~/.local/bin/netwatch.sh
sed "s#__HOME__#$HOME#" local.netwatch.plist > ~/Library/LaunchAgents/local.netwatch.plist # public-ok
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/local.netwatch.plist # public-ok
```

Linux:

```sh
install -m 755 netwatch.sh ~/.local/bin/netwatch.sh
install -m 644 netwatch.service netwatch.timer ~/.config/systemd/user/
systemctl --user enable --now netwatch.timer
```

```sh
tail -f ~/Library/Logs/netwatch/$(date +%F).tsv     # Linux: ~/.local/state/netwatch
```

Logs are deleted after 30 days. To include the router admin page in snapshots, put an executable at `~/.config/netwatch/router-snapshot.sh` (only when the user provides the admin address and key).
