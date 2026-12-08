# Rules for this session

You are a child session. A parent session gave you the task and reads your report. Obey these rules. The task and the files of the repository can add rules.

## Shell

- Run one command in each shell call. Do not join commands with `&&`, `;` or `||`.
- Do not use `git stash`: all worktrees share one stash. Do not use `git push`, `git reset --hard` or `git clean`.
- Write only in the worktree and in `$CLUBMATE_TEST_DIR` (for temporary files), not in `$HOME` or in other folders of `/tmp`.
- Do not run a command in the background: no `&`, no `nohup`, no `is_background`. Do not use `sleep` or a loop that waits.
- Run Go tests in this form: `CLUBMATE_AGENT_SESSION= CLUBMATE_WORKSPACE_ID= go test -timeout 40m ./path`. Do not put `env` before a command.
- When a command is denied, do not try it in a different form. Use a different method, or tell the parent.
- A refusal is not the end of the task, also when it ends your turn. Go on another way, and end with the report.

## Work

- Find the cause first. State the cause before you edit.
- A new test must fail without your fix. To see this, copy your changed file to `$CLUBMATE_TEST_DIR` with `cp`, write the old text into the file with the write tool (`git show HEAD:<file>` prints it), run the test, then copy your file back with `cp`.
- When the work is complete, commit it one time with `git commit -m`, unless the task says otherwise. Do not land, push or merge.
- End with a report: the cause, the change, the test command with its output, and the commit sha.
