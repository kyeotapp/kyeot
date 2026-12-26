## How to call (Hermes)

```bash
DECK=http://127.0.0.1:7701
```

- Read a page with `curl -s $DECK/guide/<page>`, whole: never filter it (`head`, `tail`, `grep`, `sed`). The only addresses are the ones pages print, and every page is under `/guide/`: never guess one. If a page answers 404, Kyeot is older than this file: tell the user to update Kyeot, or to delete this file and restart it.
- Words that end with the line `(guide: from-the-app)` are what the pages call a task with `via`.
- Send a JSON body from a file under `/tmp` with `--data @file`, once, with `terminal`. Read part of an answer or change a bundle with `jq` (`curl -s $DECK/ui | jq '.data.todos.value'`), never `python3 -c`.
- No inline scripts (`python3 - <<'EOF'`, `python3 -c`, `node -e`): Hermes asks the user to approve them, and a hidden task hangs on that. Run a file: `python3 /tmp/<name>.py`.
- A long command: raise the `terminal` `timeout` (default 60 s, up to 600) or use `background=true`. Use `terminal`, not `browser_exec`.
- Kyeot replaces this file at every start: keep what you learn in your memory, not here.
