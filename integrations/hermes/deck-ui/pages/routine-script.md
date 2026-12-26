# Script routines on Hermes: interpreter, description, monitor, cost

Use this page when: a routine runs a script (`script`, `no_agent`), a prompt routine should call the model only when its input changed, or a script calls a model.
Not for: creating a prompt routine and the first-line rule → guide/routines; when a run uploads and when not → guide/schedule; a refresh button that runs the routine → guide/refresh.

## Steps

1. **Write the script to a file under `~/.hermes/scripts/`, with the description as the docstring at the top.** First line: what it does in one sentence. After a blank line, headings and lists such as `## Targets`, `## Conditions` (priority or criteria), `## Notifications` (when it sends and when it stays quiet), `## Does not`, `## Stops`. Write it in the user's language.
   Check: every policy value in the code (numbers, dates, targets) is also in the docstring.
2. **Decide what the script prints.** A routine that only refreshes screen numbers prints nothing on success (`curl -s … > /dev/null`) and a one-line reason on failure. A routine with news prints the first-line sentence first → guide/routines.
   Check: a successful refresh run prints nothing.
3. **Create the routine with the `cronjob` tool, then set the Python interpreter in the terminal right away.**
   ```bash
   hermes cron edit <job_id> --interpreter /opt/homebrew/bin/python3
   ```
   Check: `cronjob` returned a job id and the job list shows the job.
4. **Run it once and check the result.**
   ```bash
   hermes cron run <job_id>
   ```
   ```call ui.list
   ```
   Check: it did not fail with `dependency environment interpreter is missing`, and for a refresh routine `data.<bundle name>.updatedAt` is newer than before.

## Reference

**Monitor (run the model only when the input changed).** A prompt routine gets a `monitor`: a script under `~/.hermes/scripts/` (`.sh` runs with bash) that prints only that input, with no timestamps. Hermes runs it before each fire and skips the agent, with no LLM call, when the output is the same as last time. The first fire runs every time. Your own bundles are in the `GET /ui` answer as `.data.<name>.value`; write the address out in full in the script, not `$DECK`:

```bash
curl -s {DECK}/ui | jq -c '[.data.reading.value.saved[]?.title]'
```

**A script that calls a model.** The app's costs tab counts only `state.db` sessions titled `<routine name> · <time>` toward that routine. Prompt routines get this title from Hermes automatically. A model call inside a script leaks into "direct runs" unless the script does this:

```python
JOB_NAME = "event-conference-alerts"  # same as name in jobs.json

def tag_session(output):
    sid = re.findall(r"^(?:session_id:|Session:)\s*(\S+)", output, re.M)
    if sid:
        subprocess.run([HERMES, "sessions", "rename", sid[-1], f"{JOB_NAME} · {datetime.now():%b %d %H:%M}"],
                       capture_output=True, timeout=60)

out = subprocess.run([HERMES, "chat", "-Q", "--oneshot", "--query-file", path], capture_output=True, text=True)
tag_session(out.stdout + "\n" + out.stderr)
```

After one run, check that the title stuck:

```bash
sqlite3 "file:$HOME/.hermes/state.db?mode=ro" "select source, title from sessions order by started_at desc limit 3"
```

## Rules

| Rule | Why |
|---|---|
| Set the interpreter with `hermes cron edit` right after creating a script routine | `cronjob` has no `interpreter`; left empty, the job runs with a Hermes default venv path that does not exist and fails with `dependency environment interpreter is missing` |
| Do not edit `jobs.json` by hand | Hermes owns that file |
| Do not keep policy values only in code constants. When one changes, update the constant and the docstring together | The routines screen shows the docstring; the user trusts the routine by what it says |
| Never put passwords, tokens, or account numbers in the docstring → guide/start | The app shows it as is |
| Print nothing on success in a routine that only refreshes numbers | Whatever a script prints becomes a conversation and a phone notification |
| Do not put a `monitor` on a routine behind a refresh button → guide/refresh | It skips the run, and the upload, when the input did not change, and the button times out |
| Call a model from a script only through `hermes chat -Q --oneshot` | A direct API call (Anthropic and others) leaves no record in `state.db`, so the cost never shows in the costs tab |
| Right after the call, find `session_id:` in stdout and stderr and rename the session with `hermes sessions rename <id> "<routine name> · <time>"` | Only sessions with that title count toward the routine |
| `<routine name>` must match `name` in `jobs.json` character for character, `-` included. When you rename the routine, change `JOB_NAME` too | A title that differs is counted as a direct run |
| Use neither `--source cron` nor `-c <title> --create-if-missing` | The first is rejected; the second sets the title but changes the source to `local` |

## Next

| If | Read |
|---|---|
| The prompt, the first line, or the `cronjob` call itself | → guide/routines |
| A refresh button should run this routine with no model call | → guide/refresh |
| When a run uploads empty values and when it leaves the bundle alone | → guide/schedule |
