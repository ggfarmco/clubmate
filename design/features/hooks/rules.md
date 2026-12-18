# Hooks screen: rules (18 Dec 2026)

The final set is from Claude Design on the canvas "Clubmate · Hooks" (https://claude.ai/artifact/K9aVPSpfTSVnqpuiniVoNX, page `final`; chat https://claude.ai/chat/40f6b3e2-eea2-3a10-829c-c0848d33adb3). The brief is in `design/work/hooks/prompt.md`, and round 1 is on the canvas page `r1`. The boards link cm.css (`/_blob/2849d020bc3326c5d229cd153d12b545`) and st.css (`/_blob/e1e314e36fa9a4f925d290ec5116a53e`). Both are the same bytes as `design/system/assets/cm.css` and `design/features/settings/st.css`. `F-5-Rules` is the full rule table. This file gives the decisions and the points that are not settled.

## User rulings

1. **Direction A.** Hooks is its own plugin screen. The sidebar has two event groups, Claude Code and Clubmate. The main area has "Yours · edit here" and "Set elsewhere · read-only", and a Needs trust box is on top.
2. **No Last run on agent hooks** (user, project, local, plugin, managed, Clubmate built-in). Clubmate does not record the runs of Claude Code hooks and does not wrap their commands. Clubmate hooks (scripts and actions) keep the Last run column.
3. **No Companion.** The Hooks screen is for the Mac only.

The user also gave these rulings in the earlier brief:
- The page shows all agent hook sources and edits the user, project and local settings files. The plugin, managed and built-in hooks are read-only.
- A Clubmate hook runs a shell script (it needs trust) or a Clubmate action (a trigger of the workspace).

## Boards

| Board | Shows |
|---|---|
| `F-1-Overview` | PreToolUse with every agent row state; Worktree created with every Clubmate row state; the row-state strip; the sources table |
| `F-2-Add-and-edit` | the form for an agent hook, a Clubmate script and a Clubmate action; Turn off a project hook (sheet); a prompt hook on Stop at 800 Mate light |
| `F-3-Trust` | the Needs trust box, the event card, the Allow sheet, the screen after Allow; the sheet against today's dialog |
| `F-4-Empty` | first open with no hooks of the user; an event with no hook; a repo with no `.clubmate/`; Project added |
| `F-5-Rules` | layout, row columns, states, sources, keys, words, proposals, open questions |

## Screen

- Hooks is a plugin screen (NTF rules): sidebar 256 + main area, drawn at 1280 × 800. Under 1000 pt the sidebar is a drawer (NTF-4), and the status line shows "1 needs trust".
- Sidebar, top to bottom: header 38, search 32 (`/`), Project line 30 (proposal), the Needs trust box (only while a script needs trust), the Claude Code group, the Clubmate group, and Sources at the bottom (proposal).
- Every event is in the list, also an event with no hook. Such an event shows its name faint and no count. A count shows the hooks on the event, and an amber dot shows that a script of the event needs trust.
- Claude Code events: SessionStart, UserPromptSubmit, PreToolUse, PermissionRequest, PostToolUse, PostToolBatch, Notification, SubagentStop, Stop, PreCompact, SessionEnd. Clubmate events: Workspace created, Project added (proposal: no hook exists for it today), Worktree created, Worktree removing, Session started, Turn ended, Branch landed.
- Main area: the event header (title, a caption of 2 lines at most, New hook ⌘N), then the list, then a detail panel for the selected row.

## Rows

| Kind | Columns |
|---|---|
| Agent hook | On 34 · Matcher 100 · Runs (fill) · From 110 · Timeout 64. No Last run. |
| Clubmate hook | On 34 · Does 64 (copy, script, action) · What (fill) · From 110 · Last run 170 |

- Agent rows are in two groups. "Yours · edit here" holds user, project and local hooks. "Set elsewhere · read-only" holds plugin, managed and Clubmate hooks.
- Clubmate rows are in run order: the copy, then the repo scripts, then the this-Mac scripts (proposal), then the actions.
- From is one word: user, project, local, managed, plugin, Clubmate, repo, this Mac, workspace. A read-only row has a lock before this word. The full path shows in the detail panel and in the form.
- Colour shows only a result or a need: ok in success ink, failed in danger ink, timed out and needs trust in warning ink. Sources stay plain words.
- A read-only row has a lock where the switch is, and E, P and ⌘⌫ do nothing on it.
- When the same hook is in two files, the second row is muted and says "same as user, runs once".
- An action that is off is a paused trigger, and its Last run says "paused". A script that has not run says "not run yet". A failed script shows the end of its output in the detail panel.

## Form

- One form for both kinds, with the event filled in already.
- Agent hook fields: Event, Matcher, Does (Command or Prompt), the command or prompt, Timeout, Save to (user / project / local, each with its path and who gets it).
- The Matcher field shows only for PreToolUse, PermissionRequest, PostToolUse, SessionStart and PreCompact.
- Clubmate hook fields: Event, Does (Script or Action), Lives in (repo or this Mac), then Script. An action has Action, Only when and the fields of that action.
- The change to the file shows beside the form: 360 pt for an agent hook, 300 pt for a Clubmate hook. At 800 pt it folds into one line (proposal).
- The button bar shows where the form writes, then Cancel ⎋ and Save ⌘↩. The project and repo choices say "in git" in warning ink. The button names the file, for example "Save to project" (proposal).

## Trust

- A changed `.clubmate/` shows in three places: the Needs trust box (on the sidebar), an amber dot (on the event row), and a card (above the list).
- Allow… (↩ on the row or the box) opens a sheet with the facts of today's dialog: the repo, the worktree ("the next one"), the size and SHA-256 of each script, and every file of `.clubmate/`. "Any change in .clubmate/ asks again."
- Allow ⌘↩, Deny ⎋. Deny keeps today's behaviour: the dialog asks at the next new worktree. The sheet has no 60 s timer.
- Allow ahead from the page (proposal): after the user allows the scripts on this screen, the dialog does not ask while `.clubmate/` stays the same.

## Keys

No new key except `gf` (proposal).

| Key | On Hooks |
|---|---|
| ↑ ↓ j k | move in the sidebar or the list |
| ← → h l | fold or unfold a sidebar group |
| ↩ | sidebar: go to the event's list; on a row: show its detail; on a needs-trust row or the box: Allow… |
| ⎋ | leave the form or the sheet; in the list: back to the sidebar |
| ⌥⌘← ⌥⌘→ | sidebar ⇄ main area |
| ⌘N | New hook on the selected event |
| E | edit the hook |
| P | turn the hook off or on (on a project row, a sheet shows the change first: proposal) |
| ⌘⌫ | delete the hook (asks first) |
| ⌘↩ | Save the form · Allow · Turn off in the sheet |
| ⇧⌘R | reveal the hook's file in Finder |
| gf | open the hook's file in Neovim (proposal) |
| / | search hooks: event, matcher, command, file |
| m | row menu: Edit, Turn off, Open in Neovim, Reveal in Finder, Delete |

Not used: ⌘R (a hook cannot run without its event) and ⌘S (only Cron's form uses it).

## Proposals and open points

`F-5-Rules` § 7 lists 19 proposals. Each one is a change to the product, and the user did not approve them one by one. The main ones are:
- The dock: no slot and no ⌘ number. The screen opens from ⌘K, a notification or the status line, and shows in the dock without a number while it is in front.
- The Project line and the Sources filter.
- Allow ahead from the page.
- Scripts kept on this Mac only, and the order in which they run.
- The names of the environment variables that a script gets.
- The fields of each action.
- The repo script names for the events other than Worktree created and Worktree removing.
- The Project added event.
- Turning off a project hook edits `.claude/settings.json`.
- The error texts.

Open questions (from the designer, `F-5-Rules` § 8):
1. Where is an off hook kept, so that P can turn it on again with the same lines? Claude Code's settings have no per-hook on/off field (only `disableAllHooks` for all hooks). So "off" on a user, project or local hook means that Clubmate removes the lines and keeps a copy somewhere. That place is not decided.
2. Does a script kept on this Mac (Lives in: this Mac) need an Allow, as a repo script does?
