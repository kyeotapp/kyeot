## How to call (Hermes)

```bash
DECK=http://127.0.0.1:7701
```

- Read a page with `curl -s $DECK/guide/<page>`, one page per command, whole: never pipe a page through `head`. Pages show ready-to-run `curl` commands. If a page answers 404, Kyeot is older than this file: do not guess the page; tell the user to update Kyeot, or to delete this file and restart it.
- Words that end with the line `(guide: from-the-app)` are what the pages call a task with `via`.
- Send a JSON body from a file under `/tmp` with `--data @file`. Read part of an answer or change a bundle with `jq` (`curl -s $DECK/ui | jq '.data.todos.value'`), never `python3 -c`.
- No inline scripts (`python3 - <<'EOF'`, `python3 -c`, `node -e`): Hermes asks the user to approve them, and a hidden task hangs on that. Run a file: `python3 /tmp/<name>.py`.
- A long command: raise the `terminal` `timeout` (default 60 seconds, up to 600) or use `background=true`. Use `terminal`, not `browser_exec`.
- Kyeot replaces this file at every start: keep what you learn in your own memory, not here.
