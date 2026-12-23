# Notifications

Anything running in Clubmate can raise a macOS notification: a script, a build, or an agent that has a question or waits for permission.

## `cm notify`

```sh
cm notify [--title T] [--kind K] [--workspace W] [--session S] [--quiet] <message | ->
```

`clubmate notify` is the same command. Development builds install the CLI as `cm-dev`.

- Inside a Clubmate terminal the workspace and session come from `$CLUBMATE_WORKSPACE_ID` and `$CLUBMATE_SESSION_ID`, so a plain `cm notify "Build finished"` points at the terminal it ran in. Inside an agent session of the Agents section `$CLUBMATE_AGENT_SESSION` names that session and wins over `$CLUBMATE_SESSION_ID`. `--workspace` and `--session` override them; the env session is used only when the workspace is the env workspace.
- Outside Clubmate, `--workspace` is required unless exactly one workspace is open in the app.
- `--kind` is one of `needs-input`, `permission`, `question`, `done`, `stuck`, `info` (default `info`). Any other kind is an error.
- The message is cut to 1000 characters and the title to 120 (cut, not rejected). Several words are joined with spaces. `-` reads the message from stdin, so hooks can pipe into it.
- It prints the notification id and exits 0 once the core accepted it. It never waits for the app; if the app isn't running there is no banner, and the inbox lists the notification as unhandled at the next launch.
- At most 5 notifications per 10 seconds per workspace and 20 in all; extra ones fail with `too many notifications`. Plugins posting for themselves (the agents plugin's permission, question and turn-end posts) have a budget of the same size of their own, so agents, hooks and `cm notify` using up theirs never hold back a permission request.
- `--quiet` is for hooks: it prints nothing and exits 0 when Clubmate isn't running, no workspace resolves, the message is empty, the rate limit hits or the core doesn't answer within 5 s. Other errors (an unknown kind) still fail.

Agents reach the same thing through MCP as the `notify_post` tool (`notify.post`, non-destructive): `message`, optional `title`, `kind` and `session`.

## In the app

- A notification is shown unless you are already looking at its target: the app is active, its workspace is the active one in the key window, and the session is on screen: an item the Mac reports in `ui.screen` `onScreen` (the screen in front and the chat column: `session:‹id›`, `terminal:‹id›`), or a terminal or editor surface in the main area or the sidebar (`HubFocus`). A session that another plugin's screen hides is not on screen: its permission or question only marks (pins in Waiting for you, counts on the bell) and no pane opens. Without a session the workspace being in front is enough.
- The title is the workspace name and the notification's title (the kind when it has none); the body is the message.
- Clicking it brings up the workspace's window and the session: a terminal opens on Terminals, an agent session on Agents; with Neovim in front and the session in the worktree on screen, in the chat column there (`design/features/plugin-screens/rules.md`).
- macOS asks for notification permission the first time one is shown.
- Agents: a session waiting for permission is posted through the same path as kind `permission` (a child's request that waits for its parent only once it [needs you](agents.md#needs-you)), and a pending agent question (an elicitation: AskUserQuestion, an MCP form or sign-in link) as kind `question` ("Question · <the question>"), once per request; on macOS both carry their kind icon (hand, question mark) as the notification's image. A `permission` or `question` post that names an agent session (`agt_…`) or a graph run (`gr_…`) is dropped, because that path already covers it, unless an agent posted it through MCP; `needs-input`, `done` and the other kinds are shown (skipped while that session is on screen, a click opens it).
- The agents plugin posts one `notify.posted` per pending request for the phone (not for a child's question that goes to its parent; a child's permission request that goes to its parent is posted only when it still waits after 3 minutes, see [Needs you](agents.md#needs-you)): kind `permission` or `question`, the session, its title as the title and a message that names only the kind of action ("Wants to run a command", "Wants to edit a file", "Has a question"), never the command, path or question text, because the push leaves the Mac through the relay and APNs; the phone shows the request itself when the session is opened. The Mac drops it by the rule above; the phone shows it and the workspace's push trigger [pushes](remote.md#real-push) it. It counts against the rate limit; a post over the limit is logged and dropped.
- The agents plugin also posts when a top-level session's turn ends, for the Mac and the phone alike: kind `needs-input` ("Asks you a question") when the turn is done and its last message asks a question or asks the user to act (`asks`, see [Needs you](agents.md#needs-you)), or when it is done or stopped with an error while a connect request, a Land request or a failed repo of its task waits for you, `done` ("Finished", or "Done · 3 open" with [open items](agents.md#open-items) left) when it is done otherwise, the turn is `finished` (no child session of any depth runs, waits or asks its parent, and no land review it waits for runs: a turn that ends on `review pending` posts nothing) and no gate's card waits on it (the card posted its own) and no entry of it waits in a [landing queue](agents.md#landing-queue) behind the head or blocked (the head itself is not waiting: its turn came) (an orchestrator's turns end each time a child reports; its `done` goes out with the first turn that ends after the last child, grandchild, land review or queued landing finished), `stuck` ("Stopped with an error") when it stopped with an error otherwise (the turn failed, the agent could not start, or its process died mid-turn) and no automatic retry is scheduled (a retry that gives up posts it then). The session, its title as the title, and only that generic message, never the reply or the error. Nothing is posted for a cancelled turn, a closed session, a turn that goes on with a queued prompt or a background task (it is posted when the task ends), a child session (its parent collects it), a service session (voice), a `done` or `needs-input` end of a session that waits for its own reminder, nor `done`/`stuck` for a step of a graph run (the run goes on); a graph step that asks still posts `needs-input`. Nor is `done` posted for a land review session (the session that lands gets the verdict) or for a session a cron job or a trigger started whose turn leaves no [open items](agents.md#open-items) (a job that has news says so with `notify_post`), or for a turn that only the session's own jobs or triggers started, while it owns an enabled repeating cron job that prompts it and there are no open items ("not yet, next check at 20:00"); such a session still posts `needs-input`, `stuck` and "Done · 3 open". The plugin is the only source for agent sessions: the [hooks](#claude-code-hooks) skip them. All of these name their session in `collapse`, so the phone shows only a session's latest one ([one push per session](remote.md#real-push)).
- `quiet`: a `done` of a turn in which the session asked a question (the question itself alerted, and you were there to answer it) carries `quiet: true`, and so does "Done · 3 open" (the [open items](agents.md#open-items) need no answer now). The phone adds it to its list and the lock screen with no sound or banner, replacing the question ([one push per session](remote.md#real-push)); the Mac shows its banner with no sound. `needs-input` and `stuck` are never quiet on their own.
- While you are here (at the Mac: screen unlocked, input in the last 5 min; or the Companion open on any of your devices) no notification reaches the phone. A question, permission or `needs-input` still waiting comes with sound once you leave, and quiet when it still waits after 10 min; a `done` or `stuck` goes once you leave only when you did not see it (no input on the Mac and no Companion opened after it). See [At the Mac](remote.md#real-push). Mac banners and the phone's list are not affected.
- A gate whose changed graph holds something waiting for trust posts one `needs-input` notification (title the gate's name, message "Graph changed · N waits", `session` the gate id; the Mac's source line reads "‹workspace› · Gates") when that starts, none again after a restart; it is withdrawn by `agents.changed` `resolved` with `requestKind: "gate"`, `session` the gate id and `request` "trust:‹gate id›" once the gate is trusted or nothing waits. A tap opens the gate's page ([agents § Needs you](agents.md#needs-you)).
- A plugin's post can name a page that a click opens: `notify.post` takes `open` `{section, page}` (a section id, and a page id of at most 128 characters from letters, digits and `_ . : / ? & = -`; an `open` without both is an error), and `notify.posted` carries it. It is dropped from an agent's or the CLI's post. On the Mac, a click on the inbox row or on the macOS banner opens that section at the page (the activity `<section>:page/<page>`, as a card's `activity`) and not the session; on the phone, a tap on the row in the Inbox pushes that section's page (`.section(id: section, item: page)`). The Factory's "While you were away" row opens [the page of that name](agents.md#while-you-were-away) in Agents and its retro row opens the card ([factory § The bell](factory.md#the-bell)). A card that waits for you opens the page that decides it: its gate page, else its card page (the `page` of its entry, [agents § Needs you](agents.md#needs-you)). Only the user's click moves the Mac. A tap on the phone's local notification (`openSection`, `openPage` in its `userInfo`) or on a push (`open`) opens that page above the screen the user was on, and Back returns there; without a page it opens the session or the Inbox. The words of a card's notification start with `Answer on the Mac · ` only for a phone that cannot open the page: the Mac leaves the lead out of a push to a phone with the `opensPages` feature (it sends the `macMessage`), and the phone leaves it out of its banner, its own notification and the Inbox. A notice of a secret keeps it, because only the Mac can answer it.
- An entry that another plugin sends for Needs you (a Factory card, a secrets job) posts one `needs-input` notification, none again after a restart of a plugin or of Clubmate while the same request waits ([agents § Entries from other plugins](agents.md#needs-you)).
- A gate's card (a landing past its rounds, a turn a Done gate holds, a held tool call's card) posts one `needs-input` notification when it opens, with the card's text as the message and its request id as `request` (`notify.post` takes `request`, at most 128 bytes, and `notify.posted` carries it), and none on a muted session; answering it withdraws that notification, and only that one, on the Mac and the phone ([Gates](agents.md#gates)).
- A turn end waits 5 s before it is posted (`CLUBMATE_AGENTS_END_HOLD` overrides it): a newer end of that session replaces it, and the session's next turn, permission request or question drops it. So a parent that ends a turn on each child report and then asks posts only "Has a question". Permission and question posts never wait.
- Rate limit: permission and question posts go out first, and turn ends take at most 2 of the 5 posts per 10 s of a workspace; the turn ends beyond that wait for the window and go out as one post without a session, titled "N agent sessions", listing the titles by kind ("Asks you a question: A, B" / "Stopped with an error: C" / "Finished: D · 3 open, E") with the most urgent kind as its kind, leaving out sessions whose [policy](#per-session-policy) holds that kind back. A session that ends again while waiting is listed once, with its last end.
- A notification an agent posted through MCP says "via agent" under the title.
- Agent sessions have a notification policy; see [Per-session policy](#per-session-policy).
- Every notification is unseen and unhandled unless its session was on screen when it arrived (then it is listed as handled).
  - Seen: the switcher (⌃⌘W) shows each workspace's unseen count next to it and on its button for the other workspaces of a window, and the Dock icon shows the total. A workspace's notifications become seen when its window becomes key with the app active.
  - Handled: the bell counts what is unhandled plus the waiting agent permission requests pinned in "Waiting for you" (each request once). A notification becomes handled when you click it (in the inbox or the banner), with Mark all read, or when its session is on screen (for one without a session, when its workspace is in front). A turn end (`done`, `stuck`, or a `needs-input` without `request`) of an agent session is also handled once it is out of date: the agents plugin publishes `agents.changed` `resolved` with `requestKind: "end"` when a session whose turn end it posted starts its next turn (a prompt from the Mac, the phone, a parent or a job) or is closed by you or an agent (not when it closes itself) or deleted; it remembers which sessions have a posted end in its storage, so a restart in between still sends it. The Mac marks those entries handled and removes their delivered notifications, the phone marks them read and drops them from the lock screen, and the `remote` plugin drops them from its stored queue of pushes held while you are here. A gate card's `needs-input` (it has a `request`), a post an agent made through MCP and a plugin's `always` post (the Night review) keep theirs.

## Per-session policy

Each agent session of the Agents section has a notification policy: **All** (default) shows every notification, **Needs input** only `needs-input`, `permission` and `question` ones (questions and permission requests), **Muted** none.

- A notification the policy holds back gets no banner and no sound; it is listed in the inbox history as read, so it counts neither on the bell nor on the Dock icon and is not pinned. Pending agent permission requests stay pinned in "Waiting for you" and counted on the bell whatever the policy.
- The strictest policy among the session and its parent sessions applies, so muting an orchestrator mutes its children too.
- Set it from the session's context menu in the Agents sidebar (**Notify About Everything**, **Notify Only When It Needs Input**, **Mute Notifications**; the current one is left out), with `agents.notify session=… policy=all|needs-input|muted`, or with `notify` when starting a session with `agents.new`. An agent may set it for its own session and the sessions it started.
- `agents.sessions` lists each session's own `notify` (omitted for All) and the applied `notifyEffective`.
- The Agents sidebar shows a policy other than All at the start of the session's row detail, after `AFK` when the session is in AFK mode: `Muted · …` or `Input only · …` (the applied one, so children of a muted session show `Muted` too).
- The phone companion applies the same policy: a held-back notification is added to its inbox as read and gets no local notification.
- `remote.push`, which the workspace's push trigger calls for a paired phone (see [real push](remote.md#real-push)), applies the same policy on the Mac: a held-back notification is not pushed and the trigger run's result says `held: session muted` or `held: session needs-input only`.
- A post a plugin marks `always` (`notify.post` from a plugin; an agent's or the CLI's `always` is dropped) skips the policy on the Mac, the push and the phone: the agents plugin's Night review names its muted Improve session so a tap opens it, and is still the night's one notification.
- Notifications about terminals and editor sessions are not affected.

## Inbox

The bell in the sidebar header, next to the plugin's name (in the status line while the sidebar is hidden or a closed drawer), or ⇧⌘I opens the inbox. Its count is grey: the notes not handled yet. It works whether or not macOS notifications are allowed.

- **Waiting for you**, pinned at the top: agent permission requests and questions until they are answered (or the session is deleted, or the workspace is closed; their history entries and delivered macOS notifications go too), and unhandled `needs-input` notifications. A request is held back only while you are looking at its session (the session is on screen, as for banners above) and pins as soon as you look away; other sessions of the workspace in front pin and count on the bell as usual. Once pinned, looking at the session or a window becoming key does not unpin it.
- **History**, newest first, across all workspaces: kind icon, title, two lines of the message, the source (workspace · session · "via agent"; a plugin's post may name its own source instead of the session, as a Factory card names its board, and word the text for the Mac apart from the push with `macMessage`; both are dropped from an agent's or the CLI's post), how long ago (kept current while the inbox is open), and a dot when unhandled. A menu filters by kind. An unhandled `needs-input` notification is in Waiting for you only and enters the history when it is handled. Notifications skipped because you were looking at the session are listed as read.
- Clicking a row brings up its workspace and session (or the page its `open` names, [above](#in-the-app)) and marks it handled (a pinned permission marks its history entry); opening the inbox marks nothing.
- The history keeps the last 200 notifications from the last 7 days, with their read state, in `notifications.json` in Clubmate's state directory (mode 0600: written through a 0600 temporary file and renamed, and set to 0600 on an existing file when the app starts). It remembers the last bus event it saw, so after a restart it picks up notifications posted while the app was closed (listed unhandled, without a banner; so is anything older than 30 s). If that event is no longer on the bus (a new bus database), it starts from new events; if the core cannot be asked, it keeps the remembered event and resumes from it. Writes of the file are ordered, so a save still in flight at quit cannot overwrite the final one. Entries it cannot read are skipped, not the whole file.
- When macOS notifications are off (denied in System Settings, or the permission request failed, as it does for ad-hoc signed development builds; `make app` signs with the first valid "Apple Development" identity in the keychain, `make app DEV_SIGN_IDENTITY=` builds ad-hoc), the inbox shows "macOS notifications are off" with a button to System Settings → Notifications. Clubmate asks for permission at most once per launch.

## Claude Code hooks

Claude Code can call `cm notify` from its hooks. **Settings › Agents › Claude Code › Notification hooks › Copy Hooks** (shown when Claude Code is installed) copies this snippet (with `cm-dev` in development builds); merge it into the `hooks` of `~/.claude/settings.json` yourself. Clubmate never edits Claude's config.

```json
{
  "hooks": {
    "Notification": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "[ -n \"$CLUBMATE_AGENT_SESSION\" ] || jq -r '.message // empty' | cm notify --quiet --kind needs-input --title Claude -"
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "[ -n \"$CLUBMATE_AGENT_SESSION\" ] || cm notify --quiet --kind done --title Claude Finished"
          }
        ]
      }
    ]
  }
}
```

- `Notification` fires when Claude asks for permission or waits for your input; its hook gets JSON on stdin and `jq` pulls out the message (nothing when there is none).
- `--quiet` keeps the hooks best-effort: Claude never sees an error when Clubmate is closed or busy.
- `Stop` fires when Claude finishes a turn.
- The hooks need the `cm` command on `PATH` (**Clubmate → Install “cm” Command…**) and `jq`.
- Claude running in a Clubmate terminal inherits `CLUBMATE_WORKSPACE_ID` and `CLUBMATE_SESSION_ID`, so the notification is skipped while you look at that terminal and clicking it brings you back to it. Claude in the Agents section gets `CLUBMATE_AGENT_SESSION` (passed per session through the adapter's `_meta.claudeCode.options.env`); both hooks do nothing there, because the agents plugin already posts its permission requests, questions and turn ends ([above](#in-the-app)). Hooks copied before this guard post a second notification for agent sessions; copy them again. Claude running elsewhere needs exactly one open workspace, or add `--workspace <id>` to the commands; otherwise `--quiet` drops the notification.
