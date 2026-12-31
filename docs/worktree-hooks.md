# Worktree hooks

A repo can prepare every new worktree and clean up before one is removed. This applies to worktrees made by New Worktree, `git.worktree-new` and `agents.new` with a branch, and to removal through Remove Worktree or `git.worktree-remove`. Every file is read from the worktree itself, so a branch uses its own version.

| File | When |
|---|---|
| `.clubmate/worktree-include` | After `git worktree add`: copies the listed files into the new worktree |
| `.clubmate/setup.sh` | After the copy |
| `.clubmate/teardown.sh` | Before `git worktree remove`, after the terminals that Clubmate opened for Neovim there and the agent sessions stop |
| `.clubmate/hooks/<event>.sh` | On a Clubmate event, see [Event scripts](#event-scripts) |

The Hooks screen lists these scripts beside the hooks of Claude Code, scripts of this Mac and actions, and shows which ones need trust: [hooks](hooks.md).

## Include list

One path per line, relative to the repo root; empty lines and `#` comments are skipped. Each file is copied from the worktree the new one starts from (`from`, else the folder's own checkout, home), e.g. `.env` that git does not track. A file already in the new worktree is kept. No globs and no folders; absolute paths, `..` and symlinks are refused and reported in the operation's notice, missing files are skipped. Copying needs no trust. A copy of a `.env` puts its values in one more file that an agent can read: a [.env profile](secrets.md#env-profiles) needs no copy, since all worktrees of the repo share it.

## Scripts

- Must be regular files (a symlinked script is skipped). Run as `/bin/bash -c <the approved content>` with the worktree root as the working folder, stdin closed and the environment of the Clubmate core without `CLUBMATE_*` variables, plus the event's `CLUBMATE_HOOK_*` variables (see [Event scripts](#event-scripts)).
- They share the operation's 10-minute limit; on timeout the script's whole process group is killed.
- `setup.sh` failing (non-zero exit or timeout) removes the new worktree with `git worktree remove --force`, keeps the branch, and fails the operation with the end of the script's output.
- `teardown.sh` failing is reported in the operation's notice; the worktree is removed anyway (unless git refuses, e.g. for untracked files the script left).

## Event scripts

A file `.clubmate/hooks/<event>.sh` runs on a Clubmate event. Only these six names are scripts (the events of stored secrets take no repo script, see [secrets](secrets.md#hooks)); other files in `.clubmate/hooks/` are only part of the trust key, as all of `.clubmate/` is. The Hooks screen shows them with their last run and edits the scripts of this Mac (see [hooks](hooks.md)).

| Event | Script | Runs | Read from, working folder |
|---|---|---|---|
| Worktree created | `worktree-created.sh` | In `git.worktree-new`, after `setup.sh` | the new worktree |
| Worktree removing | `worktree-removing.sh` | In `git.worktree-remove`, after `teardown.sh` | the worktree |
| Project added | `project-added.sh` | After `workspace.folder.added` | the folder's home checkout |
| Session started | `session-started.sh` | After `agents.session.started` | home checkout, in the session's worktree |
| Turn ended | `turn-ended.sh` | After each `agents.turn` | home checkout, in the session's worktree |
| Branch landed | `branch-landed.sh` | After `git.landed` | home checkout |

- Order on each event: the repo's script first, then the scripts of this Mac from the Hooks screen (`hooks.run-local`: git waits 9 minutes inside a worktree operation, else 10, and a script of this Mac has its own 8-minute deadline). If the hooks plugin is off, only the repo's script runs.
- Worktree created and Worktree removing run inside the operation and share its 10-minute limit. A failed `worktree-created.sh` (or script of this Mac) removes the new worktree, as `setup.sh` does; a failed `worktree-removing.sh` is reported in the operation's notice and the worktree is removed anyway. Two operations at the same time each run their own script.
- The other four events run after the bus event, at most 10 minutes. If the previous run on the same repo and event still runs, the new one is skipped and its last run says "skipped". A failure posts a notification and changes nothing else.
- Each script gets `CLUBMATE_HOOK_EVENT` (the event id: `worktree-created`, `worktree-removing`, `project-added`, `session-started`, `turn-ended`, `branch-landed`), `CLUBMATE_HOOK_WORKSPACE`, `CLUBMATE_HOOK_REPO` (the workspace folder), `CLUBMATE_HOOK_WORKTREE`, `CLUBMATE_HOOK_BRANCH` and `CLUBMATE_HOOK_SESSION` (empty when the event has none). `setup.sh` and `teardown.sh` get the same variables.
- The last run of each script (time, ok, failed, timed out or skipped, and the end of its output) is stored and kept after a restart.

## Trust

A script runs only once you allow it. The first time a repo's script is about to run with given contents of `.clubmate/`, Clubmate shows the approval dialog "Run .clubmate/setup.sh?" with the repo and worktree (a path over 200 characters is cut to its last 199 after a leading `…`), the script's SHA-256 and size, and a scrollable box with every entry of `.clubmate/`: the script first, then each other file's content (a symlink as its target), each under a `──── .clubmate/<name>` line. Long lines wrap, so text after a run of spaces can't hide off to the side, and control and invisible formatting characters (bidi overrides, zero-width characters, line and paragraph separators, `\r`) are shown as `\u{…}`, so the shown text can't hide or reorder what runs. `─` is escaped the same way in contents and names (and line breaks, tabs and `→` in names), so a file can't fake a `────` line; the real `────` lines are also drawn bold and highlighted, so a lookalike (`━━━━`, `————`) stays plain text. If `.clubmate/` holds more than 64 KiB (file contents plus names), or the shown text would pass 65536 characters, the script is skipped without asking. Allowing it trusts that script with that exact `.clubmate/` folder in that repo: any change anywhere in `.clubmate/` (another script, the include list, a file `worktree-include` copied there, something `setup.sh` wrote there before teardown) asks again, so keep generated and untracked files out of `.clubmate/`. A `.clubmate` or `.clubmate/hooks` that is not a real folder (e.g. a symlink) skips the scripts, and an event script that is not a regular file is skipped. If `.clubmate/` changes while the dialog is open, nothing is trusted and the run fails with "changed while the dialog was open". Files outside `.clubmate/` that the script calls (other scripts in the repo, package installs) are not covered: they are whatever the worktree's branch holds, so allow a script only in a repo whose branches you trust. Denying, no app to ask, or no answer within 60 s skips the script, reported in the operation's notice, and the worktree is still created or removed.

One Allow covers all of `.clubmate/`: when you allow one script, every script in the folder (`setup.sh`, `teardown.sh`, `hooks/<event>.sh`) is trusted with that exact folder content. Allows given before event scripts existed stay valid.

A script on an event you did not start never opens the dialog: Turn ended, Branch landed, Session started by a cron job, trigger, graph or agent, Project added by an agent, and a worktree that an agent session creates or removes. Such a script is skipped, its last run says why, the Hooks screen shows it under Needs trust, and one quiet notification goes out for each new content of `.clubmate/` (not for each event). Allow it from the Hooks screen: the dialog "Allow .clubmate/ scripts" shows every entry of the folder, as above.
