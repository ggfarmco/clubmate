# Clubmate: agents, terminals and editors of one Mac, in one app

## hub Core: clubmate-core: started by the app or the CLI when it does not run

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Storage](core/storage.roots2) | each plugin's own keys and JSON values, in plugins.db | 1 | 3 | — | — | — |
| [Workspaces](core/workspaces.roots2) | workspaces, their folders and the worktree each folder shows, in clubmate.db | 2 | 13 | Clients (show); Processes (end_workspace); Sessions (clear); Ui (workspace_gone) | — | `workspace.created`, `workspace.deleted`, `workspace.folder.added`, `workspace.updated` |
| [Clients](core/clients.roots2) | the connections: what each can do, who approves, and the stop of the core | 1 | 8 | Bus (forget); Plugins (stop_all); Processes (above); Ui (forget, watchers); Workspaces (require) | — | — |
| [Bus](core/bus.roots2) | the durable event log in bus.db: who may publish, cursors and live subscriptions | 2 | 7 | — | — | — |
| [Plugins](core/plugins.roots2) | plugin processes: how a dead or silent one comes back, and the calls passed to them | 1 | 6 | — | — | `plugin.changed` |
| [Commands](core/commands.roots2) | the commands of the core and of plugins: who may run one, and what is approved | 1 | 2 | Clients (approve, guard); Plugins (call, must_be_on); Processes (must_run); Workspaces (require) | — | — |
| [Sessions](core/sessions.roots2) | terminal sessions: each has a host process of its own, which outlives the core | 1 | 9 | Workspaces (require) | — | `session.created`, `session.exited`, `session.killed`, `session.removed` |
| [Processes](core/processes.roots2) | which processes belong to which session or registered root, and how they end | 1 | 9 | Workspaces (require) | `Plugins.plugin.changed` | — |
| [Ui](core/ui.roots2) | what plugins show, who watches it, what the user does there, what a window remembers | 7 | 17 | Clients (approve); Plugins (call, must_be_on); Workspaces (require) | `Plugins.plugin.changed` | `ui.idle`, `ui.needs`, `ui.opened`, `ui.screen`, `ui.section`, `ui.updated` |
| [Notify](core/notify.roots2) | notifications: a post is checked, counted against a budget and published | 1 | 1 | Workspaces (require) | — | `notify.posted` |

## plugin AwakePlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Awake](plugins/awake.roots2) | keeps the Mac from sleeping: the user's one choice, and the holds agents ask for | 5 | 9 | — | `Agents.agents.changed`, `Workspaces.workspace.deleted` | `awake.changed` |

## plugin AgentsPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Agents](agents/sessions.roots2) | the agent sessions: how one starts, what it is, what it waits for | 1 | 33 | Landing (finish_default); SecretAccess (caller_token); SecretStore (env_names); Turns (drop, first_prompt, forget, go_on, handed_off); Workspaces (require); Worktrees (worktree_remove) | `Workspaces.workspace.deleted`, `Workspaces.workspace.updated` | `agents.changed`, `agents.session_started`, `agents.successor` |
| [SessionPicks](agents/session_picks.roots2) | what the user picks around the sessions: one of the list, a folder, a model, a setup | 0 | 18 | — | — | — |
| [Turns](agents/turns.roots2) | a prompt, the turn it starts and what follows when it ends | 5 | 25 | Agents (card_lands, child_ended, facts, hears_end, hears_requests, may_prompt, must_be_below, stopped, turn_began, turn_finished); Asides (user_wrote); AskDocs (user_wrote); Gates (turn_began, turn_ends); Limits (turn_began, turn_ended); Notify (post); OpenItems (take_refused, user_wrote); Requests (cancel_all, forget) | — | `agents.progress`, `agents.turn` |
| [Requests](agents/requests.roots2) | what an agent asks while it works: a permission, or a question to the user | 1 | 7 | Agents (answered, facts, must_be_below, waiting); SecretCards (answered, went); Turns (users_now, waits) | `Agents.agents.changed` | — |
| [Limits](agents/limits.roots2) | the usage limits of the providers, waiting for a reset, and work at night | 4 | 9 | Agents (facts); Cron (add, delete); Turns (tell) | — | — |
| [Hub](agents/hub.roots2) | one conversation of the agents that work side by side | 5 | 8 | Turns (pass_on) | — | — |
| [Asides](agents/asides.roots2) | a side question about a session, answered apart from it | 2 | 7 | Agents (delete, may_prompt); AskDocs (ask_doc_event); Turns (pass_on) | `Agents.agents.changed` | — |
| [OpenItems](agents/open_items.roots2) | what an agent leaves for the user: open items and offers | 2 | 15 | Agents (card_waits, facts); Backlog (add); SecretStore (request_open); Turns (pass_on) | `Agents.agents.changed`, `Turns.agents.turn` | — |
| [SecretCards](agents/secret_cards.roots2) | the agents' part of a secret: who a session is, and the card that asks the user | 2 | 7 | Agents (facts); Requests (asked, withdrawn); SecretAudit (leak_seen); SecretStore (mask_values); Turns (pass_on) | `SecretStore.secrets.changed`, `SecretStore.secrets.ready` | `agents.secret_answer` |
| [AskDocs](agents/ask_docs.roots2) | documents an agent shows: questions with evidence, quizzes, guides | 5 | 12 | Agents (card_waits, facts); Asides (on_step); Docs (open); Turns (pass_on) | `Agents.agents.changed`, `Docs.docs.opened`, `Turns.agents.turn` | — |
| [Tasks](agents/tasks.roots2) | one change over several repositories, and the repositories of a workspace | 4 | 11 | Agents (card_waits, facts); Turns (pass_on, tell); Workspaces (add_folder, get, remove_folder) | `Agents.agents.changed`, `Agents.agents.session_started` | — |
| [Gates](agents/gates.roots2) | reviews that must pass before a turn is done or a change lands | 3 | 15 | Agents (card_waits, facts, unreview); Landing (gate_deleted); Turns (cancel, released, tell) | `Agents.agents.changed` | — |
| [Landing](agents/landing.roots2) | how a change of an agent lands: the gate, the queue, the answer of the user | 5 | 13 | Agents (card_waits, facts); Gates (for_landing, gate_answer, note, verdict); Tasks (land_answered); Turns (tell); Worktrees (worktree_base) | `Agents.agents.changed` | `agents.landed` |
| [Slots](agents/slots.roots2) | how many heavy commands of agents run at once | 6 | 6 | — | — | — |
| [Graphs](agents/graphs.roots2) | graphs of agent steps the user writes once and runs often | 1 | 6 | — | — | — |
| [GraphRuns](agents/graph_runs.roots2) | one run of a graph: what fires next, and where it waits for you | 4 | 11 | Agents (facts, must_be_below, new); Gates (run_ended); Graphs (ready); Notify (post); Triggers (delete); Turns (pass_on) | `Agents.agents.changed`, `Turns.agents.turn`, `Workspaces.workspace.deleted`, `graph.step.ended` | `graph.step.ended` |
| [SelfChanges](agents/self_changes.roots2) | what an agent changed in its own rules, and how the user takes it back | 6 | 8 | Agents (reminding) | — | — |
| [Endings](agents/archive.roots2) | how a session goes on elsewhere and how a task is put away | 1 | 8 | Agents (close, facts, must_be_below, succeed); GraphRuns (handed_off); Hub (handed_off); Turns (first_prompt, tell) | `Turns.agents.turn` | — |

## plugin FactoryPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Boards](factory/boards.roots2) | boards: the columns, the steps, the allowed moves and what starts by itself | 3 | 17 | Cards (board_changed, must_keep); Executor (deliver, run_of, start); Team (known, unfilled) | `Executor.run.ended` | `board.changed` |
| [Team](factory/team.roots2) | the agents of the Factory: who takes which roles, and what each one has learned | 1 | 11 | Boards (agent_in_use, fills_no_role); CardGates (agent_in_use); Memory (apply); StepRuns (agent_in_use, runs_as) | — | — |
| [Cards](factory/cards.roots2) | cards: the work that moves over a board, step by step | 3 | 26 | Backlog (board_sync, get); Boards (boards, default_board, read, take_intake); CardGates (drop); StepRuns (holds, now_on, release, tell); Team (must_have_taker); Threads (mark, moved); Ui (focus); WayToMain (forget, go) | `Backlog.backlog.ready` | `card.done`, `card.moved`, `card.queued` |
| [Threads](factory/threads.roots2) | the thread of a card: moves, posts, verdicts, marks and sent reviews | 1 | 10 | Boards (read); CardGates (resume, send_back); Cards (outside_wake, read); Executor (tree); Nvim (diffview); StepRuns (wake, works_on) | — | — |
| [StepRuns](factory/step_runs.roots2) | the pull of cards: which agent runs which step, and what becomes of the run | 2 | 13 | Boards (read); CardGates (advance, answered, drop_questions, no_question, open_question); Cards (add_conditions, hold, latest, read, set_status, waiting_cards); Executor (deliver, run_of, show, start, state_of); Retros (is_retro_of); Team (takers); Threads (brief, mark, note); WayToMain (not_landing) | `Boards.board.changed`, `Cards.card.queued`, `Executor.run.answered`, `Executor.run.asks`, `Executor.run.ended`, `Executor.run.failed`, `Executor.run.limit_over`, `Executor.run.limited`, `claim.freed`, `step.wanted` | `claim.freed`, `step.wanted` |
| [CardGates](factory/card_gates.roots2) | where a card waits for a verdict or an answer | 1 | 17 | Boards (read); Cards (add_conditions, enter, read, round, set_status); Executor (answer, run_of, start, state_of); Team (question_fallback, runner); Threads (mark, note, verdict_entry); WayToMain (go, mark_read) | `Executor.run.ended`, `Executor.run.failed` | `gate.waits` |
| [WayToMain](factory/way_to_main.roots2) | how a finished card's branch gets to the base, and how it is taken back | 1 | 7 | Boards (read); CardGates (drop); Cards (landed, landed_late, read, set_status); Executor (first_free, land, start); StepRuns (code_run, keep); Team (takers); Threads (mark) | `Cards.card.queued`, `Executor.run.failed`, `Executor.run.land_refused`, `Executor.run.land_waits`, `Executor.run.landed` | — |
| [Retros](factory/retros.roots2) | what a board learns from its finished cards, and the morning report | 2 | 8 | Boards (read); CardGates (hand_over_now, settled); Cards (give_up_card, listed, more_rounds, move, read, set_status); Executor (run_of, start); Memory (apply); Notify (post); StepRuns (last_card, release, show_last); Team (known, runner); Threads (mark, retro_line); WayToMain (retry, ungated) | `Cards.card.done`, `Executor.run.ended` | — |
| [Executor](factory/executor.roots2) | the one seam to agent sessions and git: starts a run and tells its end | 3 | 10 | Agents (close, new); Requests (elicitation); SessionPicks (reveal); Turns (answer, prompt); Worktrees (worktree_new, worktree_op_status, worktrees) | `Agents.agents.changed`, `Landing.agents.landed`, `Turns.agents.turn` | `run.answered`, `run.asks`, `run.ended`, `run.failed`, `run.land_refused`, `run.land_waits`, `run.landed`, `run.limit_over`, `run.limited` |

## plugin GitPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Worktrees](git/worktrees.roots2) | worktrees, branches and repositories of a workspace | 3 | 19 | RepoScripts (clean_up, prepare); Workspaces (set_worktree) | — | `git.outcome`, `git.worktree.created`, `git.worktree.teardown` |
| [RepoScripts](git/repo_scripts.roots2) | the scripts a repo keeps in .clubmate/, run once the user trusts them | 4 | 4 | Hooks (run_local); Notify (post); Ui (approve) | `Agents.agents.session_started`, `GitLand.git.landed`, `Turns.agents.turn`, `Workspaces.workspace.folder.added` | — |
| [GitLand](git/land.roots2) | a change lands as one commit, after its tests and the gate | 5 | 4 | Agents (stop_root); Landing (land_check, land_done, land_gate); SecretAccess (caller_end, caller_token); Slots (test_slot); Worktrees (branch_gone, lands_on) | `Sessions.session.exited`, `Sessions.session.killed`, `Sessions.session.removed`, `Ui.ui.idle`, `Ui.ui.opened` | `git.landed`, `git.ready` |

## plugin VoicePlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Voice](voice/voice.roots2) | the user talks to Clubmate: one utterance, from the press to its end | 2 | 15 | Listening (end_turn, heard_audio, listen, utterance_ended); VoiceAssistant (expect, forget, handle, over, stop); VoiceSettings (dictation_sends) | `voice.dictated` | `voice.changed`, `voice.dictated` |
| [VoiceAssistant](voice/assistant.roots2) | the Voice session: it answers a session or runs a command, as the user said | 2 | 10 | Agents (new); Commands (run); Requests (elicitation, permission, waiting_for); Turns (answer, cancel, prompt); Voice (asks, confirmed, failed, planned, spent) | — | — |
| [Conversation](voice/conversation.roots2) | the voice mode: with which session, on which device, whose turn it is | 3 | 27 | Speaking (aloud, drop_kept, go_on_speaking, keep, say_kept, start_over, stop); Voice (drop); VoiceSettings (current) | — | `voice.conversation_changed` |
| [Listening](voice/listening.roots2) | the ear of the voice mode: when a phrase is over, and what is done with it | 1 | 6 | Conversation (be_quiet, conversation, failed, from_owner, let_go, mute, opened, phrase_over, prompted, slept, stop_question, take_stop_question, user_speaks); Requests (waiting_for); Speaking (acknowledge, say, stop, voice_over, waits); Turns (cancel, prompt); Voice (drop, failed, nothing_heard, open_mic, spent, taken, to_assistant); VoiceSettings (current) | — | — |
| [Speaking](voice/speaking.roots2) | the mouth of the voice mode: what is said aloud, and what stops it | 3 | 13 | Conversation (agent_began, changed, conversation, failed, from_owner, listens_now, ring, speaks, speech_over, turn_told); Listening (forget_words, talking); Requests (waiting_for); VoiceSettings (current) | `Turns.agents.progress`, `Turns.agents.turn` | — |
| [VoiceSettings](voice/voice_settings.roots2) | the microphones, the voices and the words the recogniser must know | 3 | 7 | Conversation (settings_changed, voice_off); SecretStore (delete, fetch, set) | `SecretStore.secrets.changed` | `voice.settings_changed` |

## plugin RemotePlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Devices](remote/devices.roots2) | the phones and tablets that are paired with this Mac | 8 | 25 | Commands (run); RelayAccount (allow, register); Tunnel (allow, route, send_tickets) | — | `remote.changed`, `remote.identity` |
| [RelayAccount](remote/relay_account.roots2) | how this Mac gets into the push relay, and what it hands over there | 1 | 8 | Devices (drop_push, targets); PushRelay (push, set_phones, sign_up); Reports (install_key); Tunnel (relay_changed) | — | — |
| [Push](remote/push.roots2) | which notifications go to the phones, and which wait since you are at the Mac | 6 | 1 | Devices (here, targets); Notify (post); RelayAccount (must_work, pass_on); Triggers (add) | `Agents.agents.changed`, `Workspaces.workspace.created`, `Workspaces.workspace.deleted` | — |
| [Tunnel](remote/tunnel.roots2) | how a phone reaches the Mac from another network | 4 | 11 | Devices (tickets); RelayAccount (sign_up_now, target, token_refused); TunnelRelay (connect, set_tickets) | — | — |
| [Reports](remote/reports.roots2) | reports of bugs: this Mac sends its own, and the developer's Mac fetches all | 4 | 6 | PushRelay (bundle, drop_report, file_report, reports); RelayAccount (target) | — | — |

## plugin BacklogPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Backlog](plugins/backlog.roots2) | the tasks of a workspace, and who works on each | 3 | 18 | Agents (discussion_end, discussion_set, new); Cards (card_end, card_from_backlog) | `Agents.agents.changed`, `Workspaces.workspace.deleted` | `backlog.changed`, `backlog.ready` |

## plugin CronPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Cron](plugins/cron.roots2) | commands that run at a time or again and again | 1 | 10 | Automation (guard, may_change, run, target, tell); Workspaces (require) | `Agents.agents.changed`, `Workspaces.workspace.deleted` | `cron.ready` |
| [Automation](plugins/automation.roots2) | what cron jobs and triggers share: a stored command, run as an agent | 0 | 6 | Notify (post) | — | — |

## plugin TriggersPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Triggers](plugins/triggers.roots2) | commands that run when an event happens | 1 | 10 | Automation (guard, guard_event, may_change, run, target, tell); Bus (publish); GraphRuns (reported); Workspaces (require) | `Agents.agents.changed`, `Workspaces.workspace.deleted` | `triggers.ready` |
| [Automation](plugins/automation.roots2) | what cron jobs and triggers share: a stored command, run as an agent | 0 | 6 | Notify (post) | — | — |

## plugin SecretsPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [SecretStore](secrets/store.roots2) | tokens, passwords and keys, each with a name; the value stays in the Keychain | 4 | 16 | OpenItems (offer); SecretAccess (forget_refusals, forget_secret); SecretAudit (changed, record); Ui (approve); Workspaces (require) | — | `secrets.changed`, `secrets.ready` |
| [SecretAccess](secrets/access.roots2) | who asks for a secret, and may they have it: policy, card, grants, jobs | 7 | 9 | GitLand (test_runs); Hooks (run_secret); SecretAudit (changed, record); SecretCards (lineage, secret_ask, secret_ask_withdraw); SecretStore (facts); SessionPicks (needs_set); Ui (approve) | `Agents.agents.changed`, `Agents.agents.successor`, `GitLand.git.ready`, `SecretCards.agents.secret_answer`, `SecretStore.secrets.changed` | — |
| [SecretUses](secrets/uses.roots2) | where a value goes: a program, a request, a signature | 1 | 6 | Notify (post); SecretAccess (allow, who); SecretAudit (finish, leak_seen, record); SecretCards (lineage, session_env); SecretStore (facts, members) | — | — |
| [SecretAudit](secrets/audit.roots2) | every use, refusal and change of a secret, by name and never with a value | 3 | 7 | Hooks (run_secret); Notify (post); SecretStore (told) | — | `secrets.denied`, `secrets.leak`, `secrets.used` |

## plugin HooksPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Hooks](plugins/hooks.roots2) | the hooks of Claude Code: shown, written, allowed | 3 | 8 | Notify (post); RepoScripts (hooks_allow); Triggers (add, delete, pause, resume, show, update); Ui (approve) | — | `hooks.ready` |

## plugin MemoryPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Memory](plugins/memory.roots2) | what agents remember of a project from one session to the next | 6 | 13 | Docs (open); SecretStore (mask_text) | — | `memory.changed` |

## plugin WikiPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Wiki](plugins/wiki.roots2) | the pages that explain a project, read by the user and by agents | 3 | 7 | — | — | `wiki.changed` |

## plugin DocsPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Docs](plugins/docs.roots2) | documents, plans and pages shown beside the work | 2 | 5 | AskDocs (doc_gate) | `Workspaces.workspace.deleted` | `docs.changed`, `docs.opened`, `docs.presented` |

## plugin SearchPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Search](plugins/search.roots2) | files and text of a workspace, found while the user types | 0 | 2 | Backlog (list); Docs (list); SessionPicks (search); Wiki (search) | — | — |

## plugin TerminalsPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Terminals](plugins/terminals.roots2) | the terminals the user opens in a workspace, each with an id that lasts | 2 | 7 | OpenItems (offer); SecretAccess (caller_token); Sessions (create, kill, remove) | `Sessions.session.exited`, `Sessions.session.removed`, `Ui.ui.screen`, `Workspaces.workspace.deleted` | — |

## plugin ProcessesPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [ProcessList](plugins/processes.roots2) | the process tree of a workspace, and how the user kills what is left over | 1 | 4 | Processes (kill, tree) | `Workspaces.workspace.deleted` | `processes.killed` |

## plugin LazygitPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Lazygit](plugins/lazygit.roots2) | lazygit in a terminal, one for each worktree; off until the user turns it on | 2 | 3 | Sessions (create, kill) | `Sessions.session.exited`, `Ui.ui.opened`, `Ui.ui.screen`, `Workspaces.workspace.deleted`, `Workspaces.workspace.updated` | — |

## plugin EditorNvimPlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Nvim](plugins/editor_nvim.roots2) | Neovim as the editor of a workspace: one per worktree, started only when needed | 2 | 21 | OpenItems (offer); Sessions (create, kill); Threads (review_send); Turns (send_review) | `Sessions.session.exited`, `Workspaces.workspace.deleted` | `editor_nvim.closed`, `editor_nvim.instances`, `editor_nvim.review` |

## plugin EditorVscodePlugin

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Vscode](plugins/editor_vscode.roots2) | VS Code as the editor of a workspace: one local server, a web page per root | 4 | 10 | OpenItems (offer); Terminals (new) | `Ui.ui.opened`, `Workspaces.workspace.deleted` | — |

## app MacApp: Clubmate.app

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [MacWindow](clients/mac_window.roots2) | the window of a workspace: its sidebar, its screens, what is selected | 2 | 28 | Agents (busy, close, discard, new); MacBrowser (take_over); Nvim (close, start); OpenItems (offer_take); Terminals (busy, close, new); Ui (screen_set); Workspaces (delete, home, open, touch) | `Agents.agents.changed`, `Workspaces.workspace.deleted` | `window.left`, `window.looked`, `window.turned` |
| [MacPalette](clients/mac_palette.roots2) | the palette, the pickers and the shortcuts of the Mac app | 3 | 10 | Commands (run); Docs (list, open); MacWindow (go_screen); Search (files) | `MacWindow.window.turned` | — |
| [MacNotices](clients/mac_notices.roots2) | what the Mac tells a user who looks elsewhere: banners, the Dock, the inbox | 4 | 6 | MacWindow (reveal, shows) | `Agents.agents.changed`, `MacWindow.window.left`, `MacWindow.window.looked`, `Notify.notify.posted`, `Workspaces.workspace.deleted` | — |
| [MacBrowser](clients/mac_browser.roots2) | the browser window an agent drives and the user can take over | 2 | 12 | Notify (post); OpenItems (offer, offer_end) | `Agents.agents.changed`, `Workspaces.workspace.deleted` | `browser.handoff_ended` |
| [MacVoice](clients/mac_voice.roots2) | the microphone, the panel and the player of the voice on the Mac | 3 | 14 | Conversation (conversation, conversation_active, conversation_mic, conversation_quiet, conversation_route, conversation_set); Speaking (speech, spoken); Voice (audio, cancel, end, start, state); VoiceAssistant (confirm); VoiceSettings (microphones) | `Conversation.voice.conversation_changed`, `Voice.voice.changed` | — |

## app Companion: the app on the iPhone and the iPad

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [CompanionLink](clients/companion_link.roots2) | how a phone or a tablet reaches the Mac and what it keeps while it cannot | 4 | 18 | CompanionNotices (forget); CompanionScreens (forget, paired); Devices (close_stream, hello, open_stream, run, set_identity_colour, set_identity_name, set_macs, set_push_token, take_code); Reports (report) | `Devices.remote.identity` | — |
| [CompanionScreens](clients/companion_screens.roots2) | which screens of the phone are native and which a plugin draws | 7 | 12 | Ui (event) | — | — |
| [CompanionNotices](clients/companion_notices.roots2) | pushes, the live activity and the inbox on the phone | 4 | 11 | CompanionLink (registered, woken); CompanionScreens (push); Conversation (conversation_mic, conversation_set) | `Notify.notify.posted` | — |

## app CommandLine: `clubmate` and `cm`

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [Cli](clients/cli.roots2) | `clubmate` and `cm` in a terminal: each word is a call to the core | 3 | 15 | Clients (shutdown); Commands (run); Notify (post); SessionHost (attach, resize, type); Slots (slot_acquire); Workspaces (add_folder, delete, open) | — | — |
| [Mcp](clients/mcp.roots2) | the MCP server through which an agent sees the commands of Clubmate as tools | 2 | 4 | Commands (run) | `Plugins.plugin.changed` | — |

## host TerminalHost: clubmate-session, one for each terminal session

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [SessionHost](clients/session_host.roots2) | the process that holds one terminal session while the core comes and goes | 3 | 10 | — | — | — |

## relay PushServer: on the internet

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [PushRelay](clients/push_relay.roots2) | the server that hands a Mac's push to Apple, and keeps the reports of bugs | 6 | 8 | — | — | — |

## relay TunnelServer: on the internet

| Module | What it is | Classes | Actions | Asks | Listens to | Emits |
|---|---|---|---|---|---|---|
| [TunnelRelay](clients/tunnel_relay.roots2) | the server where a phone and its Mac meet when they share no network | 3 | 6 | PushRelay (mac_of) | — | — |
