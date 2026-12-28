# Commands and actions that act on server-side view state (main 4ae9ace6f)

For acceptance point 7. Format: action | place | state it reads today | id it must take.
The tables record the original call sites. The migration notes below give the explicit targets and retired calls. A check mark identifies a direct reading of the original implementation.

## Changes the wrong object with no guard

| Action | Place | Reads | Must take | repeat |
|---|---|---|---|---|
| ✔ terminals ui close | plugins/terminals/main.go:350 | `selected/<ws>` | sessionId | none |
| ✔ terminals ui restart | plugins/terminals/main.go:392 | `selected/<ws>` | id | none |
| processes ui kill | plugins/processes/actions.go:38, kill.go:15 | pid + session in memory | pid + start time | none |
| ✔ processes.kill-orphans, ui orphanKill | plugins/processes/actions.go:40,62 | session; empty = the whole workspace | session, or all: true | none |
| ✔ wiki ui delete | plugins/wiki/ui.go:595 | selected page, else the newest | page | none |
| wiki ui restore | plugins/wiki/ui.go:618 | selected page + change | page, change | keyed |
| ✔ backlog linkField, attachField, attach drop | plugins/backlog/ui.go:614 | selected task | task | keyed |
| backlog unlink, detach | plugins/backlog/ui.go:479-487, 706 | selected task | task + ref | keyed |
| ✔ agents.new, ui new, newWith, first start | plugins/agents/spawn.go:112,246; actions.go:281; picker.go:366; firststart.go:94 | worktree of the selected session | worktree | keyed |
| agents picker start | plugins/agents/picker.go:360-450 | p.picker | agent, worktree | keyed |
| agents chatNew | plugins/agents/chat_panel.go:497 | root and review on screen | root, review | keyed |
| agents open-items keys | plugins/agents/open_actions.go:233-301 | cursor of the queue | session, item | safe |
| agents openSendAll | plugins/agents/open_actions.go:221 | drafts of all sessions | the answers | safe, per item |
| agents folder, archive, cleanup, repos sheets | folder_sheet.go:131, archive_sheet.go:112, cleanup_sheet.go:204, repos_sheet.go:199 | one sheet per workspace | full list + seen | none |
| agents gateSave | plugins/agents/gates_ui.go:349-492 | p.gateSheet | gate + all fields | keyed |
| agents main-slot actions with a page selected | actions.go:145, graphwire.go:174 | p.selected, p.queue | the route | by action |
| editor-nvim.restart, ui restart, .terminal | tuihost/host.go:204,275; editor-nvim/commands.go:39 | active root | root | none |
| ✔ editors ui sendReview, sendCard (done in #65.5) | plugins/editors/internal/reviews/sheet.go | none: the sheet is the route of one review | review + seen | keyed |
| editors.open with a relative path | launch/open.go:61 | active root | absolute path or root | none |
| git branch switch | plugins/git/branches.go:69 ✔ | current worktree of the folder | repo, root | none |
| ✔ hooks save, toggle, delete (done in #65.5) | plugins/hooks/screen.go, press handlers | none: the press names them | hook, project, seen | save keyed; toggle and delete: none |
| ✔ secrets import (done in #65.5) | plugins/secrets/view_import.go, saveEnv | none: the submit has the file, each tick and mask, and seen | file, seen, all choices | none |
| ✔ factory idea add, talk | plugins/factory/view_idea.go:170 | form.Board, `lastboard/<ws>` | board | keyed |
| factory card move, priority return | view_card.go:1063, 409 | form.Step, else the first other step | card, step | keyed |
| factory without (expert) | view_opinions.go:353 | form.Step, cursor | card, seat | safe |
| factory gate answers by key | view_gate.go:599-857 | shownGate, shownCard, queue | request + seen | safe; the final step: none |
| factory parts key retry | view_parts.go:752 | cursor | part | keyed |
| factory waitSave | view_cardwait_form.go:252 | form.At, form.Step | card, step, waits | keyed |
| factory day cleanup key | view_day_tidy.go:385 | cursor | note | keyed |
| any ui.event on a legacy slot | internal/rpc/legacy.go:67 | stored page choice | goes away with slots | goes away |

`repeat` is defined in architecture.md D5. none = `offline: "refuse"`: with no link the button says so. Agent sends (send, starter, sendBack) are keyed; decide answers are safe; a land, a merge and a delete are none.

## Changes data from a form kept on the server (the object is named, the text is not)

agents: send, starter, attachSelection, sendBack, decide answers, awayAct, trustConfirm. cron: save (drafts[ws]). backlog: edit save, start, discuss.
factory: card edit, team apply, make agent, profile save, merge apply, branches apply, discuss start, council form, instructions, link, share leave (verified below), attachPick.
secrets: save, delete, deleteProfile, exportKey, saveEnv, readEnv, saveRules, export audit. editors: sendCard.
All become a form route: the submit carries every value and the revision that the person saw.

## Automatic paths that read what is on screen

- agents: unload guard (unload.go:34), renderFactoryChat (cardneeds.go:553), openOnSelect, setScreen, refuseStart, offerRepos, takeFocusAfter.
- git: `ui.idle` removes kept worktrees (kept.go:31 ✔, main.go:60 ✔).
- editors: ✔ disk.go and count.go read `client.where` (done in #65.5). editor-nvim: Roots from `ui.screen`. terminals: LastUsed. voice: ✔ the page comes with the voice turn (done in #65.5).
- ✔ capture.look {selected} asks the client (done in #65.5). agents.place {selected}: ask the client instead.
- core: approvals, report and browser pick the client that shows the workspace (approval.go:293) → the client of the person who caused it.

## Storage that is deleted

The exact list by plugin is in architecture.md D4, Миграция. Never delete by a prefix for all plugins: `run/` is real data in secrets and graphs.

## Closed for #65.13

Factory share leave uses the board in the route. livePress and roomPress resolve its link, leaveBoard sends that link’s board to factory.team-leave, and only success replaces the page with factory.needs. No linked board means no leave.

## Agents targets after assembly

| Press | Object or client state | Check |
|---|---|---|
| awayKey | The report parameter supplies the cursor. A move replaces that route. Return resolves the report from the same list. | away_events.go, awayPress |
| reposAct | The client owns the cursor and folds. The session and repository row identify Fix, Leave, Open and Code. Return uses the button under that row. | repos.go, reposAct and testRepositoryKeysStayOnThisClient |
| elicitAct | The session comes from the route. The node names the elicitation. A missing id fails before a response. | elicit_view.go, elicitAct |
| discussBoard | An empty pick removes the board parameter. Send checks the board reference against the offered boards. | discuss_card.go, discussRoute and discussAct |

These are code checks. The two-device exercise is separate.

## Closed for #64 (dev-plan, 25 Dec, code at 58d659fa0)

✔ = I read the function myself; the rest comes from a survey that read the function.

| Action | Place | Reads today | Must take | repeat |
|---|---|---|---|---|
| ✔ cron, triggers: any unknown id | plugins/internal/automation/selection.go:90, help.go:61 | falls to the FIRST job | id; unknown = `gone` | - |
| cron and triggers commands | plugins/cron/commands.go, plugins/triggers/commands.go | `id` in the arguments; empty = `unknown job ""` | the same, required in the schema | run: none; pause, resume, update: keyed; delete: none |
| cron ui save | plugins/cron/edit.go:243 | agent, model, effort of the server draft | all values + seen | keyed |
| triggers ui openSession | plugins/triggers/main.go:221 | selected trigger | session | local, no write |
| ✔ processes ui kill | plugins/processes/kill.go:15 | session and pid in memory, no start time; row id = pid | pid + start, session | none |
| ✔ processes.kill-orphans | plugins/processes/actions.go:40 | takes no arguments | session, or all: true | none |
| processes reveal | plugins/processes/actions.go | selected row | pid + start | local, no write |
| terminals.close, terminals.busy | plugins/terminals/main.go | an empty id does nothing and says nothing | id, else refused | none |
| terminals LastUsed, bellSeen | plugins/terminals | `ui.screen` | `opened {id}` | safe |
| ✔ wiki ui restore | plugins/wiki/ui.go:618 | selected page and `u.change` | page, change | keyed |
| ✔ wiki ui newPage | plugins/wiki/ui.go:652 | current folder of the workspace | root | keyed |
| wiki read mark | plugins/wiki/read.go | set when the page is drawn | `opened {page}` | safe |
| ✔ backlog detach | plugins/backlog/ui.go:706 | selected task + index in the list | task + kind and ref | keyed |
| ✔ backlog unlink | plugins/backlog/ui.go:706 | selected task | task + other task | keyed |
| backlog agent, model and board pick | plugins/backlog/ui.go (`w.pick`, ✔ `w.send`) | memory of the workspace | all values in the submit | keyed |
| ✔ backlog note | plugins/backlog/ui.go (`w.noting`) | selected task | task + seen | keyed |
| backlog.reveal, `fromView` | plugins/backlog | moves the shared selection | id; answers `nav` or `offered` | safe |
| docs open with root, from | plugins/docs/main.go ✔ | arguments of the caller widen the access | an opaque grant that the plugin made | safe |
| git branch switch, branch of another worktree | plugins/git/branches.go:91 ✔ | sets the current worktree for all | repo, root; the reply names the other root | none |
| git kept worktrees | plugins/git/kept.go ✔ | `ui.idle` | timer + `client.where`; the Neovim pane opens `editor-nvim.pane {root}` | - |
| editor-nvim.reveal, status send, start | plugins/editor-nvim, plugins/internal/editorroot/roots.go:65 | active root | root | none |
| ✔ editors.review without cwd | plugins/editors/internal/reviews | active root | cwd or root | keyed |
| ✔ editors.selection | plugins/editors/internal | the last screen | the client that is asked | - |

## Closed for the Factory card (part 12 of #65, 26 Dec, code at d3e89602d)

I read each function myself. `plugins/factory/`.

| Action | Place | Reads today | Must take | repeat |
|---|---|---|---|---|
| merge apply | view_merge.go `applyMergeForm` | the board of the page; every value from the form of the seat (`f.Merge.next`); the settings that the form was opened with, checked by `args.expect` (`errMergeStale`) | board, every value, the settings that the person saw | none |
| branches apply | view_branches.go `applyBranches` | the board of the page; base and name from the form of the seat; `ExpectBase`, `ExpectName` (`errBranchesStale`) | board, base, name, the two that the person saw | none |
| attachPick | view_attach.go | the card of the page, the row of the press; the form holds only the search, the extra rows and an error | card, place | safe: a place that is there is not added twice |
| lookAtPage | view_pr.go | the front page of the Mac (`ui.screen`) or the page a phone opens; it starts a read of the forge and changes nothing of the user | the card of the opened route | safe |

### Proof for #65.12

- `factory.card` addresses a card and optional subpage. Move, priority, edit, wait, attach, discussion, expert and part actions read the selections from that address. `TestFormOfOneViewerStaysThere` reopens the two addresses. `TestTwoCardClientsPostToTheirOwnRoute` repeats a post on each of two cards through the core.
- `factory.gate` names the card and the request. The key node carries the revision that the buttons use. `TestCardRoutes` changes the next step before Approve. `TestFormOfOneViewerStaysThere` changes the merge destination before A. `TestPullRequestUntilMerged/github` sends both approvals through the core.
- `factory.workflow` supplies the board to merge and branches. `TestWorkflowApplyCarriesBothEndsAndRejectsStaleSettings` checks the payload and a change of the settings. Part 13 registers this route.
- The card and gate readers call `lookAtPage` with the address of the read. The pull request test waits for both copies of the gate to show the same repository revision.
