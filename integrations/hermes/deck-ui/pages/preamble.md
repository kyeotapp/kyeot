## How to call (Hermes)

```bash
DECK=http://127.0.0.1:7701
```

- Read a page with `curl -s $DECK/guide/<page>`. Pages show ready-to-run `curl` commands. The address is local only and has no authentication.
- Write a JSON body to a file under `/tmp` and send it with `--data @file`. Change a bundle with `jq` and a file.
- No inline scripts (`python3 - <<'EOF'`, `python3 -c`, `node -e`): Hermes asks the user to approve them, and a hidden task (a quiet button, a tick) then hangs on that approval. Write the script to a file and run `python3 /tmp/<name>.py`.
- A command that may take long: raise the `terminal` `timeout` from the start (default 60 seconds, up to 600) or use `background=true`. Use `terminal`, not `browser_exec`.
- This file is replaced every time Kyeot starts: keep what you learn in your own memory, not here.
