# Hooks

The `hooks` plugin shows every hook the user has and edits the ones that can be edited. It has two kinds:

- **Claude Code hooks** (agent hooks) live in settings files. The plugin reads the user file (`~/.claude/settings.json`, `$CLAUDE_CONFIG_DIR` honoured), the picked project's `.claude/settings.json` and `.claude/settings.local.json`, the managed settings and their drop-ins, enabled Claude Code plugins and Clubmate's own gate hooks (`agents.builtin-hooks`). It writes only the user, project and local files. A write keeps every other key and byte of the file and refuses a file that does not parse.
- **Clubmate hooks** run on eleven Clubmate events: `worktree-created`, `worktree-removing`, `project-added`, `session-started`, `turn-ended`, `branch-landed`, and for stored secrets `secret-requested`, `secret-used`, `secret-denied`, `secret-leak-seen`, `secret-changed` (see [secrets](secrets.md#hooks)). A hook is a script in the repo (`.clubmate/hooks/<event>.sh`, owned by the `git` plugin, see [worktree hooks](worktree-hooks.md)), a script of this Mac, or an action. The secret events take no script of a repo, and `secret-requested`, which decides about a use, takes only a script of this Mac.

## Screen

The `hooks` section (icon `link`, order 38, `phone: false`) has the client screens `hooks.list {event?, hook?, project?, search?}` and `hooks.edit {event?, hook?, project?}` (a sheet; `hook` edits that hook, without it the form makes a new one on `event`). Both are `needs: ["local"]`, so a paired device is refused. It has no ⌘ number: it opens from ⌘K "Hooks", and the dock shows it under More until the user moves it. The Companion does not list it (`phone: false`, see [remote](remote.md#compatibility-with-store-builds)). The design is in `design/features/hooks/` (`rules.md`, boards F-1 to F-5).

- **State.** What is picked (event, hook, project, search text) is in the params of `hooks.list`, the folds and the typed form are on the client, and the plugin keeps none of it: two windows show two projects at the same time. Without `event` the first event with a hook of the user is picked, without `project` the first folder. A project that left the workspace is `gone`.
- **Reading.** The list is read once for each workspace and project and kept in memory; a page that finds it older than 2 seconds shows it and reads again behind it, and draws only when something changed. Each command that changes a hook, `workspace.created` and `workspace.updated` drop it.
- **Actions.** `toggle`, `delete`, `reveal` and `nvim` carry `{project, hook, seen}`, `allow` carries `{project}` or `{event}`, `save` carries `{project, hook?, seen?}` and every field. Without a name the plugin refuses and changes nothing; an unknown hook is `gone`. The id of a settings hook is its place in the file, so after a delete another hook can have it: `seen` is the version of the hook that the press was made on. When that version is not at its place any more, a press on a settings hook is `gone`, each time: a `stale` answer would let the client put the typed text over the other hook. The text stays in the form until Cancel. A script of this Mac and a trigger keep their id, so there an old press is `stale`, and the reply of a stale `save` has the hook as it is now. A `save` with the same request id runs once (its id is in storage, `saved`).
- **Sidebar.** Search field (`/` focuses it; it filters events by name, matcher, command, file and source), the Project line (a select with more than one folder), the Needs trust box (only while a script needs trust, one Allow… per repo or per script of this Mac), then the groups Claude Code (35 events) and Clubmate (11 events). Every event is listed; one with no hook is faint with no count. A count is the hooks on the event; `●` in warning ink in front of it marks an event that has a script that needs trust. ← → fold a group.
- **Main.** The event header (title, caption, New hook ⌘N), a muted error line when `errors` is not empty, the `disableAllHooks` line, the Needs trust card, then one table and the detail panel of the picked row.
  - Agent events: columns On 34 · Matcher 100 · Runs · From 110 · Timeout 64, in two groups, "Yours · edit here" (user, project, local) and "Set elsewhere · read-only" (plugin, managed, Clubmate). There is no Last run column: Clubmate does not record the runs of Claude Code hooks. A hook that is in two files shows the second row muted with "same as user, runs once".
  - Clubmate events: columns On 34 · Does 64 · What · From 110 · Last run 170, in run order: the copy list, repo scripts, scripts of this Mac, actions. Last run reads `ok · 1 h`, `failed`, `timed out`, `skipped`, `not run yet`, `paused` (an action that is off) or `needs trust` (Allow… is on the card above the table and in the detail panel).
  - On cell: `●` on, `○` off, `▲` needs trust, 🔒 read-only (plugin, managed, Clubmate and repo rows).
  - An event with no hook shows one sentence and New hook. With no hook of the user at all, nothing is picked and the main area says "No hooks of yours yet." and names the events that Clubmate's own hooks are on.
- **Detail panel.** From (and who gets the hook), Runs or Does, Matcher, Timeout, File, Also in, Last run with the end of a failed script's output, and the buttons Edit, Turn off / Turn on, Open in Neovim (it names the editor the user chose and is hidden without one), Reveal in Finder and Delete. A read-only row shows "Set by …" and no Edit, Turn off or Delete.
- **Form.** Its text stays on the client until Save ⌘↩ sends all of it. Agent hook: Event, Matcher (only for events that take one, with the hint of the first event as placeholder), Does (Command or Prompt), the text, Timeout, Save to user / project / local (project and local only with a folder; the project choice says "in git"; fixed while editing). Clubmate hook: Event (fixed while editing a script of this Mac), Does (Script or Action), Lives in (this Mac), the script; or Action (prompt an agent, start a session, notify), Session (prompt only) and the text. `secret-requested` is always a script. Beside the fields an agent hook shows the line that goes and, as the user types, the line that comes; a Clubmate hook that is edited shows its text as it is now. The button and the foot name where it writes ("Save to project"). A refusal keeps the text. Only `command` and `prompt` hooks open in the form; `http`, `mcp_tool` and `agent` hooks can be turned off and on, deleted, and opened in their file. A hook that is off cannot be edited: "Turn it on first". A second script of this Mac on the same event is refused: edit the one that is there.
- **Turn off a project hook.** P on a project hook asks at the button: "Turn off in .claude/settings.json?" ("Your team loses this hook when you commit the change.", marked "in git"); Turn off ⌘↩ runs `hooks.toggle`, Cancel closes it. Other sources turn off at once.
- **Allow.** Allow… calls `hooks.allow` (`project` for the repo's `.clubmate/`, `event` for a script of this Mac) in the background, because the dialog can wait for the user for 60 seconds, and draws again when it ends.
- **Keys.** See [shortcuts](shortcuts.md#plugin-buttons): ⌘N, E, P, ⌘⌫, ⌘↩, ⇧⌘R work while the button is on screen; ↑ ↓ j k, ← → h l, ↩ and `/` are the tree's and table's own. The row menu `m` and `gf` (open the file in Neovim) need a row menu and a chord on a table; Open in Neovim is a button without a key until then.

## Commands

Only `hooks.list` is agent-visible (MCP tool `hooks_list`); it is read-only. The actions of the screens follow the same rule: one from an agent session (`ev.Agent` or a caller) that would change a hook is refused. Every command that changes a hook is for the user: a call from an agent session (`CLUBMATE_AGENT_SESSION`, also through `cm`) is refused, and each argument is checked before anything is written.

| Command | What it does |
|---|---|
| `hooks.list {project?}` | `{project, projects, events, needsTrust, disabled, errors}`. `events` lists the 35 Claude Code events, then the eleven Clubmate events, each with `{group, id, name, takesMatcher, matcherHint, hooks: [row]}`, empty events included. `needsTrust` is `[{repo, changed, mac?}]`. `errors` holds files that did not parse and plugins that did not answer (`git`, `triggers`, `agents`); the rows that did load are still returned. |
| `hooks.save {source, event, text, project?, matcher?, kind?, timeout?, action?, session?, replace?, seen?}` | Adds a hook, or replaces the one `replace` names (`seen`: only when it is still that version). `project` and `local` need `project`. `source` is `user`, `project`, `local` (a settings file; `kind` `command` or `prompt`), `mac` (a script of this Mac) or `workspace` (an action). Returns `{id?, path?}`. |
| `hooks.delete {id, project?, seen?}` | Deletes a settings hook, a script of this Mac, an action trigger or a hook that is off. A repo script or a read-only hook is refused. |
| `hooks.toggle {id, project?, seen?}` | Turns a hook off or on. Returns `{id, on}`; the id of a settings hook changes when it goes off. |
| `hooks.allow {project}` or `hooks.allow {event}` | `project`: runs `git.hooks-allow` for the folder's `.clubmate/`. `event`: opens the Allow dialog for this Mac's script on that event and records its hash. Returns `{allowed}`. |
| `hooks.new` | Hidden, user-only: opens `hooks.edit` in the app that calls, for the project and event that its Hooks screen shows; the app menu's ⌘N runs it while the Hooks keys are in front. |
| `hooks.run-secret {workspace, event, input, dropEnv}` | Hidden; only the `secrets` plugin may call it. Runs the script of this Mac on a secret event with `input` on stdin, 5 seconds at most. Returns `{ran, output, failed, hash}`. |
| `hooks.run-local {workspace, event, dir, env}` | Hidden; only the `git` plugin may call it (refused for any other `via` and for an agent). Returns `{ran, failed}`. The manifest timeout is 600 s, because git waits up to 9 minutes inside a worktree operation and 10 for the other events. |

### Row

`{id, source, path, editable, manageable, on, kind, matcher, text, timeout, sameAs, what?, needsTrust?, legacy?, action?, session?, lastRun?, trigger?}`.

- `source`: `user`, `project`, `local`, `managed`, `plugin`, `clubmate` (Clubmate's own gate hooks, read-only), `repo` (a script or the include list in the repo's `.clubmate/`), `mac` (a script of this Mac), `workspace` (an action).
- `kind`: Claude Code hooks have `command`, `http`, `mcp_tool`, `prompt` or `agent`; only `command` and `prompt` are `editable`. Clubmate hooks have `script`, `copy` (`.clubmate/worktree-include` on `worktree-created`, read-only) or `action`.
- `manageable`: the row can be turned off and deleted (user, project, local, this-Mac and action rows made here, and any hook that is off).
- `lastRun` `{at, status, tail}` appears only on Clubmate hooks; agent hooks never have it. `status` is `ok`, `failed`, `timed out` or `skipped`.
- A hook that is off keeps its row (`on: false`) with an id that starts with `off_`.

## Agent hooks that are off

Claude Code has no per-hook off switch. `hooks.toggle` removes the entry from its file and stores the whole `claudehooks.Stored` (file, event, matcher, indexes, exact text) under `off/<id>` in the plugin's storage; turning it on puts it back at the same place (see `plugins/hooks/claudehooks`). The store survives a restart of the plugin and of the core. If storing fails after the file was changed, the entry is put back at once. A hook that is off cannot be edited: turn it on first.

## Scripts of this Mac

A script of this Mac is one per workspace and event. It runs for every repo's event, after the repo's own script: git runs the repo script, then calls `hooks.run-local`.

- Storage: the script file is `local/<workspace>/<event>.sh` in the plugin's state folder, and the key `local/<workspace>/<event>` holds `{script, sha256, savedAt, off?}`. The last run is `runs/<workspace>/<event>`, written only after the run ends.
- Trust: saving from the screen (`hooks.save`, user-only) records the hash, so it needs no Allow. When the file on disk differs from the recorded hash (edited outside the screen, or gone), the script does not run, the row shows needs trust, its last run reads `skipped`, and one quiet notification goes out for each change. `hooks.allow {event}` shows the file in the Allow dialog and records its hash. No dialog ever opens from `hooks.run-local`.
- A run is `/bin/bash -c <content>` in `dir`, in its own process group, with an 8-minute deadline and stdin closed; the environment is the core's without `CLUBMATE_*`, plus the `CLUBMATE_HOOK_*` variables git sends. The output tail (4 KiB) is the last run. A failed script returns `failed`, which makes a failed `worktree-created` script remove the new worktree, as a repo script does.
- **Secret events** run through `hooks.run-secret`: the event is JSON on stdin, stdout (64 KiB at most) is the answer, stderr is the last run's output, the deadline is 5 seconds and the folder is the script's own. The environment also has no name of a stored secret. A changed `secret-requested` script posts no notification of its own; the secrets plugin tells you.
- A second call for the same workspace, event and folder while the first runs is skipped and recorded.

## Actions

An action is a trigger. `hooks.save {source: "workspace", event, action, text}` calls `triggers.add` with `on` = the event's topic (`worktree-created` → `git.worktree.created`, `worktree-removing` → `git.worktree.teardown`, `project-added` → `workspace.folder.added`, `session-started` → `agents.session.started`, `turn-ended` → `agents.turn`, `branch-landed` → `git.landed`, the secret events → `secrets.used`, `secrets.denied`, `secrets.leak`, `secrets.changed`; payloads in [triggers](triggers.md#hook-events)), `owner: "none"`, and the name `hook: <event> · <action>`.

| `action` | Trigger command | Args |
|---|---|---|
| `prompt` | `agents.prompt` | `session` (default `{{payload.session}}` on `session-started` and `turn-ended`; the other events name no session, so `session` is required), `text` |
| `new` | `agents.new` | `prompt` |
| `notify` | `notify.post` | `title` (the event's name), `message` |

An action has no `match`, so it runs on every event of its topic in the workspace, and it keeps the triggers' default loop guard (more than 10 runs in a minute pause it, and the user resumes it). An action that prompts or starts an agent on `turn-ended` can feed itself, so write its text with that in mind. Off is `triggers.pause`, on is `triggers.resume`, delete is `triggers.delete`. The list shows triggers on a hook topic that this plugin made or whose name starts with `hook: `; only the ones this plugin made can be changed here. Ask an agent for the runs of an action (`triggers_show`); the phone has them in its Triggers section.
