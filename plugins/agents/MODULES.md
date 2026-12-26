# Modules of `plugins/agents`

The map names the owner of each piece of data and of each file, so new code has one place to go. Rules: `docs/code-structure.md`.
A new row, or a port between two modules, needs the user's yes first. The package `internal/<module>` of a module in the table does not.
Only the files of a module write its sections of `record` (`record.go`, `landing` is the struct `landingSection`). Another module asks through a port.
`main.go`, `components.go`, `actions.go`, `commands.go` and `ui.go` are wiring: they shrink, and new code does not go there.

## Modules

| Module | Owns | Sections | Packages | Files |
|---|---|---|---|---|
| sessions | Which sessions exist: identity, status, parent, storage, the event log | core, origin | eventlog, starts, uistate | main.go, session.go, record.go, lifecycle.go, lineage.go, roster.go, order.go, places.go, once.go, unload.go, names.go, language.go, age_words.go, views.go, retention.go, removal.go, bundle.go, header_facts.go, commands.go, components.go, events.go, saved.go |
| runtime | The agent process: catalog, install, sign-in, start options, stop, wake | start | fakeagent, procgroups, runtime | agent.go, catalog.go, modules.go, install.go, signin.go, spawn.go, place.go, procs.go, sessionenv.go, envdrop.go, attach.go, background.go, subagent.go, suspend.go, watchdog.go, setup.go, agentwork.go, firststart.go, firstrun.go, settings.go, settings_agents.go, router.go, promptarms.go, prompts.go, throttle.go, closeafter.go, arms.go |
| turns | One turn and the queue of prompts, waits for limits and network | turnQueue | - | turn.go, queue.go, queue_view.go, steerhold.go, wait.go, netretry.go, limitwait.go, handofflimit.go, compaction.go, failure.go, rewind.go, checkpoint.go, turn_handoff.go, dropped.go, code_step.go, cardguard.go |
| landing | The way of a branch into main: queue, land review, finish | landing | - | landqueue.go, landqueue_ask.go, landqueue_warn.go, landgate.go, landing.go, landrows.go, landcheck.go, landahead.go, landcarry.go, cardland.go, finish.go, autoclose.go, rules_landqueue.go |
| gates | Done, tool-call and trust gates, held turns and calls | gating | - | gates.go, gates_done.go, gates_sheet.go, gates_trust.go, gates_ui.go, gates_view.go, turngate.go, heldreview.go, heldcard.go, callhold.go, callblock.go, toolgate.go, toolhook.go, review.go, review_progress.go, review_prompt.go, verdictprune.go, trustneeds.go, graphwire.go |
| asking | What waits for the user: questions, open items, permissions, Needs you, notifications, the news of the page "While you were away" | asking | asking, news | asked.go, answer_read.go, rules_answer.go, elicit.go, elicit_view.go, elicit_labels.go, elicit_board.go, open.go, open_actions.go, open_backlog.go, open_draft.go, open_markers.go, open_state.go, open_view.go, offer.go, perms.go, secretask.go, pluginask.go, rules_pluginask.go, inbox.go, runneeds.go, cardneeds.go, rules_cardshown.go, rules_posted.go, needs_answered.go, waiting.go, decide.go, decide_actions.go, decide_pass.go, decide_read.go, decide_talk.go, decide_view.go, rules_flow.go, rules_away.go, cardnotify.go, notifier.go, reminders.go, phone.go, newswire.go, away_events.go, away_view.go |
| askdocs | Ask docs and docs an agent shows | askDocs | askdoc | askdoc.go, askdoc_aside.go, askdoc_card.go, askdoc_hold.go, askdoc_page.go, askdoc_prompt.go, askdoc_replace.go, askdoc_state.go, askdoc_view.go, elicit_askdoc.go, docs.go |
| transcript | Entries, folding, images, search in a session, the result of a session | transcript | imaging, textsearch, transcript | transcript.go, rules_materials.go, materials.go, transcript_groups.go, transcript_slim.go, transcript_view.go, thought_open.go, images.go, upload.go, search.go, digest.go, plain.go, result.go, result_command.go, result_facts.go, result_fold.go, result_landing.go, result_state.go, result_transcript.go, result_view.go |
| list | The sidebar list: groups, order, archive, cleanup | - | repocache | sidebar.go, maclist.go, rules_maclist.go, folders.go, folder_sheet.go, folderlist.go, older.go, rules_closed.go, rules_rows.go, rules_folds.go, closed_side.go, archive.go, archive_sheet.go, cleanup.go, cleanup_sheet.go, rowmarks.go, sessiongroups.go, sessions_delta.go, runrows.go, dockrows.go, activities.go, workspace_activity.go, picker.go, jump.go, repocache.go |
| chat | The chat column and the composer | - | claudectx | ui.go, view.go, object_menu.go, chat_panel.go, composer_chip.go, context_view.go, actions.go |
| sidetalks | Asides and discussions | sideTalks | - | aside.go, aside_phone.go, aside_send.go, aside_view.go, discuss.go, discuss_card.go, quiet.go, rules_discussion.go, rules_quiet.go, rules_talkdock.go, rules_talkreads.go |
| tasks | Tasks across repos, connected repos, worktree facts | taskLinks | - | repos.go, repos_sheet.go, repos_view.go, connect.go, connect_view.go, task.go, task_view.go, tasklinks.go, worktrees.go, base.go, trees.go |
| handoff | A session continues in a new one | handoff | - | handoff.go, handoff_auto.go, handoff_next.go, cardhandoff.go, rules_handoff.go |
| hub | Messages between sessions, memory blocks | hub | hub | hub.go, hubacross.go, neighbours.go, memoryblock.go, memorypush.go |
| measure | Usage, spend, outcomes, traces, time and tokens of turns and tools | - | limits, provenance, repairs, turntimes | usage.go, spend.go, outcomes.go, trace.go, attribution.go, repairs.go, times_command.go, times_events.go, times_keeper.go, times_stops.go, times_stops_view.go, times_view.go |
| slots | Resource slots of the Mac, a session's waits for them | slots | hostload, resources | slots.go, slots_view.go, testslot.go |
| night | Night mode | - | - | night.go, night_prompts.go, night_report.go, night_session.go |
| self | Changes an agent makes to Clubmate | - | memoryfiles, selfrepo | self.go, self_apply.go, self_undo.go |
| masks | Secret values never reach a transcript | - | masking | masking.go |
