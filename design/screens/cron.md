# Cron: job list and job page, Mac, iPhone and iPad

Source: `plugins/cron/{view,edit,flow,help,main,commands,fire,news,reminders,activities}.go`, `plugins/cron/plugin.json`, `plugins/internal/automation/{runs,result,selection}.go`, `plugins/internal/agentpick/agentpick.go`, `client/Clubmate/App/{WorkspaceSettings,SettingsNavigator}.swift`, `client/ClubmateKit/Sources/ClubmateKit/{SettingsPage,MovedPlaces}.swift`, `client/Clubmate/SDUI/{RunstripNodeView,FlowDiagram}.swift`, `client/Companion/SDUI/{SectionScreen,Collections,Content,Placeholder}.swift`, `client/Companion/Plugins/More/MorePlugin.swift`, `client/Clubmate/App/ClientHost.swift`, `client/Clubmate/SDUI/ScreenPane.swift`, `docs/cron.md`, `docs/shortcuts.md`. The Mac rows were looked at in the app; the iPhone and iPad rows are read from the code at 58d659fa0.

| Today | Place | Device |
|---|---|---|
| **Ways in** | | |
| Row "Cron" (clock), caption "Jobs that start agents at a set time", value = number of jobs, or "off" / "failed" | Settings › Workspace › Automation | Mac |
| Row "Cron" (clock) | More tab, between Processes and Triggers | iPhone, iPad |
| "Cron" entry with the detail "Settings"; command "Ask an agent to add a cron job" (the only cron command shown there) | ⌘K | Mac |
| Click on a cron notification opens the page of the job | notification | Mac; what a tap opens on the phone is `unverified` |
| Settings search finds the Cron row | Settings search field | Mac |
| **List** | | |
| The list stands in the left column over More; the picked job is at the right, its row is marked. With the left column hidden or in portrait the list opens over the page | list | iPad |
| Row: icon in a circle, title, detail under it, no arrow. On iPhone and in a narrow window: icon with no circle, arrow | list | iPhone, iPad |
| Bar of the list: system back to More, name of the section, Inbox; on iPad the workspace under the name and no voice button | bar | iPhone, iPad |
| **Nothing picked**: "No Job Selected", "Pick a job to open it." | right part | iPad |
| Back chip with the workspace name; title "Cron"; primary button "New job" (plus) that asks an agent for a job | list header | Mac |
| Title "Cron"; no "New job" button. A new job starts from the page "How cron works" | navigation bar | iPhone, iPad |
| Row "Workspace of this page · the window shows ‹other›" with "Show in window" when Settings shows another workspace than the window | above the list | Mac |
| First row "How cron works" (info.circle, muted) opens the help page | list | all |
| Job rows, sorted by name. No groups, no filter, no sort choice | list | all |
| Row facts: name; next run as `15:04` within 24 h, else `Jan 2 15:04`, in the time zone of the job; "paused" when paused | list row | all |
| Row icon: clock; pause.circle when paused; red xmark.circle when the last run failed | list row | all |
| Row marked by default: the job opened last in this run of the app, else the first job, else the help page | list | Mac; iPhone and iPad mark no row before a tap |
| Row menu: "Run now" ("Run once" while paused), "Pause" / "Resume", "Edit", "Duplicate", "Delete" | right click; long press on the phone | all |
| Swipe left: the first two enabled entries without a confirmation ("Run now", "Pause" or their paused forms) | list row | iPhone, iPad |
| Row menu "Edit" opens the form of the job | right click | Mac |
| "Edit" in the row menu and on the page opens the form as a sheet; what was typed stays on the device until Save or Cancel, also after a restart of the app | long press; header | iPhone, iPad |
| Row menu "Duplicate" makes a copy; the Mac opens the page of the copy. The phone does not open the copy | right click / long press | all, with the difference |
| Confirmation "Delete cron job “‹name›”?" with "Delete" and "Cancel" | dialog | all |
| **Job page: header** | | |
| Back chip "Cron" | header | Mac; the system back button on iPhone and iPad |
| Icon clock or pause.circle; title = job name | header | all |
| The name stands in the text; it moves to the bar when the header leaves the page. The buttons of the header scroll with it | header, bar | iPhone, iPad |
| Badges "paused"; "failed" (danger); "missed 1 run" / "missed %d runs" (warning) | header | all |
| "Ask an agent" (sparkles, primary): opens a new session draft "Change the cron job “‹name›” (‹id›): " | header | Mac only; the Settings page adds it, not the plugin |
| Active job: "Run now" (play.fill), "Pause". Paused job: "Resume", "Run once". The first one is primary for the plugin, but the Mac draws it secondary because "Ask an agent" is primary | header | all; primary only on iPhone and iPad |
| "Edit" (pencil) | header | all |
| "Duplicate" | header | Mac; in ••• "More Actions" on iPhone and iPad |
| "Show session", only when the owner session is in the list; opens that session | header | Mac; in ••• on iPhone and iPad |
| "Delete" (danger), with the same confirmation as in the list | header | Mac; in ••• on iPhone and iPad |
| Buttons become icons, then go into •••, when the header is narrow | header | Mac |
| **Job page: rows** | | |
| "Schedule": words ("Every day 09:00", "Every 15m", "Once at 2026-01-02 15:04", "Cron …") and the cron expression | property row | all |
| "Next run": `Mon, Jan 2 · 15:04` and "in less than a minute" / "in N min" / "in N h" / "in N days" | property row | all |
| "Next run" while paused: "none while paused" and "paused by you, Jan 2" or "paused, Jan 2 · ‹reason›" | property row | all |
| "When missed" menu: "Run once when Clubmate is back" / "Skip it and wait for the next run"; saves at once | property row | all |
| "Agent" (only for a job that starts an agent): button "‹Agent› · ‹Model› · ‹Effort›" or "‹Agent› · Default" | property row | all; opens a panel only on the Mac |
| Agent panel: columns Agent, Model, Effort with one choice in each; "Default"; an agent that cannot run is disabled with "can't run here" and the reason | popover of the Agent button | Mac |
| Agent panel note: "Models and efforts as ‹Agent› reported them in its latest session." or "‹Agent› hasn't run here yet, so it uses its own model and effort. Its list fills in after its first session." | popover | Mac |
| Agent panel button "Use ‹Agent›'s defaults" when a model or an effort is set | popover | Mac |
| "Worktree" (only for a job that starts an agent): "new worktree ‹branch›", "the owner's worktree" or "the main checkout" | property row | all |
| "Owner": session title, or "nobody — failures go to the inbox" | property row | all |
| **Job page: what it does** | | |
| "Does" diagram: schedule → action card → where ok and failed runs go. Action card: "Start an agent", "Prompt a session", "Emit an event", a command title with "plugin command", or "A command that is no longer installed" | under the rows | Mac; on iPhone and iPad the row "Does" says it in words: "Start an agent · Claude · Default · new session", "Send a prompt to ‹session›" or the title of the command |
| Diagram: ok and failed counts on the ports; the prompted session as a card with its status and "prompted Jan 2" (click opens the session), or "a closed session"; ends "Runs", "Inbox" or the owner | diagram | Mac |
| Diagram tooltips: "ok: the prompt reached the session"; "failed runs go to the owner session"; "ok runs go to the owner session"; "ok runs stay in Runs below"; "failed and missed runs post to the inbox; ok runs stay in Runs" | diagram, pointer | Mac |
| Diagram is dim and the ok edge says "paused" while the job is paused | diagram | Mac |
| Prompt in 3 lines, "Show all" / "Show less" | card under the diagram | all |
| "Show as JSON" / "Hide JSON": the command and its arguments | under the prompt | all |
| **Job page: runs** | | |
| Banner "Missed ‹Mon, Jan 2 · 15:04› — not run: Clubmate was closed or the Mac asleep" with "Run it now" | above the runs | all |
| "No runs yet. The first one is in …." or "No runs yet." | in place of the runs | all |
| "Runs · N" with counts for ok, failed, missed, running and skipped | runs header | all |
| Runs are folded at first; a click or `h` opens them | runs header | Mac; always open on iPhone and iPad |
| Time line: one dot for each run with a tooltip (time · status · result), a "now" line, a dashed "next" ring while the job is on, hatched "paused" spans; a click selects a run | in Runs | Mac; iPhone and iPad have the title "Runs · ‹n›" and the legend, no line |
| Table When, Status, Result; newest first; at most 100 runs | in Runs | all |
| Equal runs in a row are one line ("16:20 – 15:46", "ok ×18", "same result: …") that opens and closes | table | all |
| Run statuses: ok, failed, missed, skipped | table | all |
| Result words: "started ‹session›"; "prompted ‹session› · its turn N started"; "emitted “x”"; "… · done"; "not run — ‹reason›"; "its session was deleted"; "its session is closed" | table | all |
| Skip reasons: "the session was busy"; "no app was open to approve it"; "Clubmate was closed or the Mac asleep; the policy skips it"; "the previous run was still running"; "its owner session is closed"; "Clubmate could not tell whether its owner session is open" | table | all |
| "Show log" on a failed run: opens the page of that run | table | all |
| "Show the latest run as JSON": opens the page of the latest run | under the table | all |
| **Run page** (`cron.run {id, run}`), opened by a tap on a run, "Show log" or "Show the latest run as JSON" | | |
| Header: icon and name of the job, badge of the result, time of the run; "Open session" when Clubmate still knows its session | header | all |
| Rows "When", "Result"; the JSON of the run, always open | body | all |
| Back goes to the page from which the run was opened | bar | iPhone, iPad |
| The job was deleted or the run is no longer in its history: "Not Found" | page | iPhone, iPad |
| "Sort" menu with the three columns; a choice gives the error alert "Couldn't Do That" | above the table | iPhone, iPad |
| **Edit form** (in place of the rows, header with pencil) | | |
| "Save" (primary; secondary on the Mac beside "Ask an agent"), "Cancel" | Mac: header. iPhone and iPad: the bar of the sheet, "Cancel" left and "Save" right, with the name of the job over the fields | all |
| "Name", placeholder "What the job does" | field | all |
| "Schedule", placeholder "0 9 * * 1-5, 15m or 2026-11-02T09:00:00+01:00" | field | all |
| "Time zone", placeholder "Local time; used by cron expressions" | field | all |
| "Prompt", 6 lines, placeholder "What the agent should do"; for another command "Arguments", 4 lines, placeholder "{}" | field | all |
| "Agent": the same button as on the page; the choice waits for Save | field, only for a job that starts an agent | all; does nothing on iPhone and iPad |
| "Worktree", placeholder "New worktree branch; empty for the main checkout" or "… for the owner's worktree" | field, only for a job that starts an agent | all |
| "When missed", the same two choices | field | all |
| Error line in danger ink ("Give the job a name.", "Arguments: not a JSON object: …", schedule errors); the typed values stay | in the form | all |
| Typed values stay when the page is left and after a restart of the app; Save and Cancel drop them. ⎋ goes to the list and keeps them | form | Mac |
| The command of a job cannot be changed, and there is no form for a new job | form | all |
| **Help page "How cron works"** | | |
| "Ask an agent to add one" (primary): starts a session with the title "New cron job" | header | all |
| Sample diagram | under the header | Mac; nothing in its place on iPhone and iPad |
| Caption "Can run on · ↩ asks an agent for a job on the selected schedule"; table Schedule, Example, Yours, with "Ask an agent" in each row: "on a calendar", "on an interval", "once" | page | all |
| "Sort" menu above that table; a choice does nothing | page | iPhone, iPad |
| Facts: Can do, Missed runs, Owner, Worktree, Overlap, Failures | page | all |
| **Keys** | | |
| ⇥ from the header into the list; ↑ ↓ choose; ↩ opens; ⎋ or ← leaves the list, the next ⎋ goes one level up | Settings page | Mac |
| ⌘R Run now / Run once; P Pause / Resume; E Edit / Cancel; ⌘S Save; ⌘⌫ Delete | job page | Mac |
| ⌘N asks an agent for a job | help page, and the app menu while the Cron list has the keys | Mac |
| j / k cards, ↩ open, ⇥ / ⇧⇥ edges in the diagram; ← / → runs on the time line; j / k or ↑ / ↓, l / → open, h / ← close, ↩ link in the table | job page | Mac |
| **States** | | |
| Empty: "No cron jobs", "A job starts an agent at a set time." and "New job"; the row "How cron works" stays | list | Mac |
| Empty: only the row "How cron works" | list | iPhone, iPad |
| Loading: spinner; after 6 s "Cron did not answer", "Check the connection and try again." and "Try again" | page | Mac |
| Loading: spinner | page | iPhone, iPad |
| The plugin refuses the page: "Can't Load Cron", the reason, "Try Again"; the app also tries again by itself. With a kept page the page stays under "Can't Load Cron · ‹reason›" | page | iPhone, iPad |
| Plugin off: "Cron is off", "It doesn’t run. Its commands and agent tools are gone until you turn it on." and "Turn On" | page | Mac |
| Core slow or cut: the page draws at once from the copy on this Mac, also after a restart of the app. A page that this Mac never opened shows the spinner. An action with no core is not queued: the banner says "Can't ‹button› — ‹this Mac› is offline · as of ‹time›" | page | Mac |
| Plugin stopped or crashed: a card with the plugin, the reason, the last error and one button "Restart" above the last copy of the page; the page stays | page | Mac |
| Workspace closed: "‹name› is not open", "Open it to see its folders, jobs and processes" and "Open ‹name›"; "No workspace is open." | page | Mac |
| The shown job goes away, or a link names a job that is gone: the page goes back to the list | page | Mac; `unverified` on iPhone and iPad |
| Offline: the kept page stays, also after a restart, with "Offline · as of ‹time›"; a destructive action is grey with "Can't ‹verb› — ‹computer› is offline · as of ‹time›", any other one is not queued and gives the same words in an alert; a page with no copy says "Page Not Saved on This iPhone" with "Try Again" | page | iPhone, iPad |
| Plugin stopped: "Cron stopped", the last error, "Restart" over the kept page; with no copy the same words in the middle of the page | page | iPhone, iPad |
| Running: no sign that a run is in flight. A run shows only after it ends. "Run now" during a run writes a skipped run | page | all |
| A one-time job goes away after an ok run; after a failed run it stays, paused | list | all |
| **Outside the screen** | | |
| Notification "Cron job paused" ("‹name›: ‹error›") after 3 failed runs in a row | notifications, inbox | all |
| A job with no owner: "Cron job failed: …" and "Cron job missed a run: Clubmate was closed or the Mac asleep; the policy skips it", with the job name as the title | notifications, inbox | all |
| A failed job in the broken group: "could not run: ‹reason›" | "While you were away" page | Mac; on the phone `unverified` |
| A one-time job that prompts its own owner makes that session look running until it fires | Agents list | all |
| No badge and no status bar item | — | all |

## Where the view state lives

The server keeps no view state of Cron. The page names its job, its run and its form in the route (`cron.list`, `cron.job`, `cron.run`, `cron.edit`), and each action sends the id of its job.

| View state | Where on the Mac |
|---|---|
| Open job, run or form | `Place` of the workspace in the storage of the app, so it is there after a restart. The Mac shows the form in place of the job page |
| Row marked in the list | memory of the app |
| Typed values of the form | storage of the app, one draft for each job; dropped by Save and Cancel |
| "Show as JSON" open | the open page |
| Refusal of the last Save | the open form, until the next Save |
| Fold of Runs, "Show all" of the prompt | memory of the app, for each job |

On the iPhone and the iPad the open page is in the pages of the tab, and copies and drafts are in the storage of the app; each device has its own. A store build has the old pages through the adapter of the core.

"When missed" and the Agent of the page are settings of the job, not view state.

## Does nothing or is missing on the phone

- The Agent button sends its action with no value and the plugin drops it with no message (`plugins/cron/edit.go:273-276`). So the agent, the model and the effort of a job cannot be changed on the phone.
- The "Does" diagram and the time line of runs. The row "Does" says what the job starts; when the session was prompted last and where failed runs go are not in the rows.
- No "New job" on the list and no "Ask an agent" on the job page.
- "Sort" on the runs table gives an error; "Sort" on the help table does nothing.
- "Duplicate" gives no page: from the list nothing opens. On the job page the phone probably selects the original again (`unverified`).
- "Ask an agent" on the help page starts the session, but the reply has nothing that the phone can open. The session shows in Agents.
- No keys on an iPad with a keyboard: the shortcuts of the plugin buttons are not bound.
- No "Turn On" when the plugin is off.
