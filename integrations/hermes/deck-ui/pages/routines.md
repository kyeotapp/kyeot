# Creating a routine on Hermes

Use this page when: you create or edit a cron job with the `cronjob` tool, for a screen refresh or for anything else.
Not for: the deck-side rules of a daily refresh (when to upload, when not) → guide/schedule; a script routine (`script`, `no_agent`), `monitor`, or cost → guide/routine-script; a refresh button → guide/refresh.

## Steps

1. **Confirm the schedule and what it computes with the user in one sentence.**
   Check: the user agreed.
2. **Write the prompt.** In the user's language. It has four parts, in this order:
   - First sentence: what the routine does, in one sentence. The app shows only this sentence as the routine's description and never sends the full prompt.
   - The work: where the numbers come from, the bundle name, the exact bundle shape, and the upload command with the address written out in full (`{DECK}/data/put`, not `$DECK`: a routine run starts without that variable). Then: "If the reply is not ok, leave the reason in one line. Do not touch the spec."
   - For a routine that only refreshes numbers: "If the upload worked, answer only [SILENT]."
   - Last sentence, word for word or translated: "Start the final answer with one plain sentence that says what happened (no paths, exit codes, or formatting), then a blank line, then the details. Write the answer in the app's polite tone (Korean: 해요체). If there is nothing to tell, answer only [SILENT]."
   Check: the first sentence says what the routine does, and the last sentence is there. A routine run does not read these pages, so a rule that is not in the prompt does not exist for it.
3. **Create the job.** Set the time the user asked for. Use `deliver="local"` when no other notification is needed.
   ```
   cronjob(action="create",
           name="revenue-tab-refresh",
           schedule="0 8 * * *",
           deliver="local",
           prompt="Refresh the revenue tab numbers every morning. Compute daily revenue for the last 7 days, monthly revenue for the last months, and revenue by source. Write the result to /tmp/revenue-data.json as {\"name\": \"revenue\", \"data\": {\"ranges\": [{\"key\": \"day\", \"label\", \"items\": [{\"label\": \"11/09\", \"value\"}], \"head\": {\"label\", \"value\", \"unit\", \"change\"}}, {\"key\": \"month\", ...}], \"bySource\": [{\"label\", \"value\"}]}}. Keep every label in the user's language, and upload it with curl -s -X POST {DECK}/data/put -H 'Content-Type: application/json' --data @/tmp/revenue-data.json. If the reply is not ok, leave the reason in one line. Do not touch the spec. If the upload worked, answer only [SILENT]. Start the final answer with one plain sentence that says what happened (no paths, exit codes, or formatting), then a blank line, then the details. Write the answer in the app's polite tone (Korean: 해요체). If there is nothing to tell, answer only [SILENT].")
   ```
   Check: `cronjob` returned a job id and the job list shows the job.
4. **Run it once right away** in the terminal, then read the bundles.
   ```bash
   hermes cron run <job_id>
   ```
   ```call ui.list
   ```
   Check: `data.<bundle name>.updatedAt` is newer than before the run.
5. **Tell the user it is created, and when it runs.**

## Reference

The phone notification for a routine shows only the first line of its result.

| First line | |
|---|---|
| "3 new contests, the first closes on Jan 3" (「새 대회 3건, 가장 빠른 마감은 1/3」) | Good |
| "Appended today's entry to notes/2026-12.md. The export script exited 0." | Bad: process |
| "Hello! Here is today's briefing." | Bad: says nothing |
| "**Contests · 12/21**" | Bad: a title. The notification then falls back to the start of the whole text |

The bridge quietly skips a run that leaves only `[SILENT]` or an `{"ok":true,…}` reply: no conversation, no notification.

## Rules

| Rule | Why |
|---|---|
| Start every result with one plain sentence that says what happened for the user, then a blank line and the details | The notification shows only the first line |
| Put the news in the first line, not the process: no file paths, exit codes, or "I ran the script" | The user should learn what happened from the notification alone |
| No heading, bold, link, or list mark in the first line, and at most 80 characters, in the user's language | A line that looks like a title is dropped, and the notification falls back to the start of the whole text |
| Write the first line in the app's polite tone (Korean: 해요체 such as 「~했어요」, not 「~했다」), even when the prompt is written plainly | The app speaks to the user in that tone |
| End every prompt with the last sentence from step 2 | A routine run does not read these pages |
| Write plain Markdown and write times out (`Fri 12/11 17:00`) | Discord-only marks such as `<t:…:R>` show up as raw text in the app |
| Keep the routine's policy visible: numbers, dates, and targets go in the first sentence or the script's description, not only in code | The routines screen is where the user decides to trust a routine |
| Never put passwords, tokens, or account numbers in a prompt → guide/start | Prompts are stored in plain text, and the app shows the description as is |
| Say the routine is created only after `cronjob` returned a job id and the job list shows it | A routine only described in the conversation never runs |
| Do not edit `jobs.json` by hand | Hermes owns that file; use `cronjob` or `hermes cron edit` |

## Next

| If | Read |
|---|---|
| The routine runs a script, should skip runs when nothing changed, or calls a model from a script | → guide/routine-script |
| When a run uploads and when it leaves the bundle alone | → guide/schedule |
| The screen should have a button that runs this routine now. Its `routine` field takes this job's id as `jobs.json` lists it | → guide/refresh |
