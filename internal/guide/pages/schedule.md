# Refreshing numbers on a schedule

Use this page when: the user says "refresh it every morning" (「매일 아침 갱신해 줘」), or you create or edit any routine or scheduled job, also one unrelated to screens.
Not for: a refresh button on the screen → guide/refresh; the shape of a bundle → guide/data; a tab that does not exist yet → guide/new-screen.

## Reference

The deck does not run jobs and does not compute numbers. The scheduled job (a routine) is yours: you create it with your own scheduler. The spec was uploaded once when the tab was built and stays as is. Each run only computes the numbers and uploads the bundle.

What one run reports is the run record:

| The run | What the user gets |
|---|---|
| Worked and has nothing to tell (a run that only refreshed numbers) | Nothing. It is kept only in the routine's run history |
| Worked and has news | A conversation and a phone notification. The notification shows only the first line |
| Failed | A failed run. The reason stays in the conversation |

## Steps

1. **Confirm the schedule and what the job computes with the user in one sentence.**
   Check: the user agreed to the time and the content.
2. **Check that the tab and its bundle exist.**
   ```call ui.list
   ```
   Check: the screen is in `screens` and the bundle name is in `data`. If the tab is missing, build it first → guide/new-screen.
3. If your connection added a section at the end of this page, read it before this step. **Create the job in your scheduler.** Write into the job itself everything a run needs: where the numbers come from, the bundle name, the exact bundle shape, and the upload call. A run does not read these pages. The run computes the numbers and uploads the whole bundle:
   ```call data.put name=revenue
   <the whole bundle object, in the same shape as the first upload>
   ```
   Check: your scheduler returned a job and its job list shows it.
4. **Run the job once right away.** Then read the state again with `ui.list`.
   Check: `data.<bundle name>.updatedAt` is newer than before the run.
5. **Tell the user it is created, and when it runs.**

## Rules

| Rule | Why |
|---|---|
| The job uploads only the bundle. Do not let it touch the spec | The spec only holds placeholders; a spec upload on every run makes a new version each time |
| Upload on every run that could read its source, also when the source has nothing new: send the same shape with empty lists or zeros | A refresh succeeds only when the bundle is uploaded; otherwise it ends in an error or times out after about two minutes |
| When the run could not read the source, do not upload made-up zeros. Leave the bundle as it is | Zeros would look like real numbers, and the bundle's `updatedAt` would say it was just read |
| Do not let a job that sits behind a refresh button skip a run because its input did not change | The skipped run uploads nothing, and the button waits until it times out |
| Send the whole bundle every time → guide/data | An upload replaces the whole bundle; a run that sends only today's part erases the rest |
| A run that only refreshes numbers reports nothing when it worked, and one line with the reason when it failed | Whatever a run reports becomes a conversation and a phone notification |
| Start a report that has news with one plain sentence that says what happened | The phone notification shows only the first line |
| Give the routine a one-sentence description of what it does, and write its policy where the user can see it: targets, conditions, when it notifies, what it does not do, when it stops | The app's routines screen shows these, and the user trusts a routine by them |
| Say the routine is created only after your scheduler returned a job and lists it | A routine only described in the conversation never runs |
| A routine that uploads its own bundle again needs no confirmation each run; that exception to asking first is in → guide/start | The user asked for it when they agreed to the schedule |

## Next

| If | Read |
|---|---|
| The screen should also have a button that runs the refresh now | → guide/refresh |
| The bundle shape or a path is unclear | → guide/data |
| The bundle belongs to a template tab | → guide/templates |
| The upload came back with a `reason` | → guide/replies |
