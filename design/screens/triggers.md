# Triggers: list and trigger page, iPhone and iPad (no Mac screen)

Source: `plugins/triggers/{view,help,drawn,chain,main,fire,shape,rules_place,commands}.go`, `plugins/triggers/plugin.json`, `plugins/internal/automation/{runs,result,selection}.go`, `client/ClubmateKit/Sources/ClubmateKit/{MovedPlaces,PaletteModel}.swift`, `client/Clubmate/App/NotificationFocus.swift`, `client/Companion/SDUI/{ScreenPage,SectionScreen,Collections,Content,Placeholder}.swift`, `client/Companion/Plugins/More/MorePlugin.swift`, `docs/triggers.md`. Read from the code; the list was also looked at in the simulator.

| Today | Place | Device |
|---|---|---|
| **Ways in** | | |
| Row "Triggers" (bolt) | More tab, after Cron | iPhone, iPad |
| No screen, no Settings page, no ⌘K entry for the section | — | Mac |
| A link or a notification of a trigger asks the plugin for its place and opens: Settings › Connections; the Hooks page; or the session it belongs to | other screens | Mac |
| A trigger with no session: dialog "“‹name›” runs in the background", "This trigger has no session to show. An agent can change it, pause it or delete it.", "Ask an agent" (session draft "Change the trigger “‹name›” (‹id›): ") | over Agents | Mac |
| Banner "This trigger is gone" | bottom of the window | Mac |
| **List** | | |
| The list stands in the left column over More; the picked trigger is at the right, its row is marked. With the left column hidden or in portrait the list opens over the page | list | iPad |
| Row: icon in a circle, title, detail under it, no arrow. On iPhone and in a narrow window: icon with no circle, arrow | list | iPhone, iPad |
| Bar of the list: system back to More, name of the section, Inbox; on iPad the workspace under the name and no voice button | bar | iPhone, iPad |
| **Nothing picked**: "No Trigger Selected", "Pick a trigger to open it." | right part | iPad |
| First row "How triggers work" (muted) opens the help page | list | iPhone, iPad |
| Trigger rows sorted by name. No filter, no sort choice | list | iPhone, iPad |
| Row facts: name; what it waits for; "paused" or "paused · ‹error›" | list row | iPhone, iPad |
| Row icon: bolt; pause.circle when paused; red xmark.circle when the last run failed | list row | iPhone, iPad |
| Groups "from graph ‹title›" ("a graph run" when the title is not known) with the number of triggers; rows without the prefix "‹title›: " | under the own triggers | iPhone, iPad |
| Groups are folded, except the one with the selected trigger; a tap folds or opens | group row | iPhone, iPad |
| Row menu: "Run now" ("Run once" while paused), "Pause" / "Resume", "Delete" | long press | iPhone, iPad |
| Swipe left: "Run now" and "Pause", or their paused forms | list row | iPhone, iPad |
| Confirmation "Delete trigger “‹name›”?"; for a graph trigger also "Graph ‹title› passes work along it; without it the run stops at this step."; "Delete" and "Cancel" | dialog | iPhone, iPad |
| No "Edit", no "Duplicate" and no form: only an agent changes a trigger | — | all |
| **Trigger page: header** | | |
| The name stands in the text; it moves to the bar when the header leaves the page. The buttons of the header scroll with it | header, bar | iPhone, iPad |
| Title = trigger name; badges "paused", "failed" | header | iPhone, iPad |
| "Run now" (primary) and "Pause"; while paused "Resume" (primary) and "Run once". For a graph trigger none is primary | header | iPhone, iPad |
| "Delete" (danger) with the confirmation of the list | ••• "More Actions" | iPhone, iPad |
| Graph trigger: "created by graph ‹title›" | header, second line | iPhone, iPad |
| Graph trigger: "Open graph" | header | iPhone, iPad; it moves only the Mac |
| **Trigger page: diagram** | | |
| Caption "In graph ‹title› — this trigger is one of its edges", "last time · …" or "what it waits for and what it does" | above the diagram | iPhone, iPad |
| Diagram: event → limits → action → where the runs go | under the caption | drawn on no device; iPhone and iPad show "Drawn on the Mac" |
| **Trigger page: rows** | | |
| "When": the event in words and its filters ("status done", "asks a question", "cron job ‹name›", …) | property row | iPhone, iPad |
| "Limits": "up to N runs a minute"; "runs overlap" when that is on | property row | iPhone, iPad |
| "Paused": the error that paused it | property row | iPhone, iPad |
| "Owner": "graph ‹title›", "added by ‹plugin›", the session title, or "nobody — failures go to the inbox" | property row | iPhone, iPad |
| "Agent" (only for a trigger that starts an agent): button; plain text for a graph trigger | property row | iPhone, iPad; the button does nothing |
| "Does": "Start an agent · … · new session"; "Send a prompt to …"; "Emit the event “…”"; a command title; "Run a command that is no longer installed" | property row | iPhone, iPad |
| Prompt in 3 lines, "Show all" / "Show less" | card | iPhone, iPad |
| "Show as JSON" / "Hide JSON" | under the prompt | iPhone, iPad |
| **Trigger page: runs** | | |
| "Runs" and "No runs yet." | in place of the runs | iPhone, iPad |
| "Runs · N" | runs header | iPhone, iPad |
| Lanes diagram of the runs | in Runs | drawn on no device; "Drawn on the Mac" |
| Table When, Event, Status, Result; newest first; equal runs in a row are one line that opens and closes | in Runs | iPhone, iPad |
| Event words, for example "run now by you", "‹session›'s turn 2 ended · done", "from cron ‹job›" | table | iPhone, iPad |
| Statuses ok, failed, skipped; results in the words of the Cron page, and the skip reason "emitted by another agent session" | table | iPhone, iPad |
| "Open session" on a failed run whose session is in the list | table | iPhone, iPad |
| "Show the latest run as JSON": opens the page of the latest run | under the table | iPhone, iPad |
| **Run page** (`triggers.run {id, run}`), opened by a tap on a run, "Show log" or "Show the latest run as JSON" | | |
| Header: icon and name of the trigger, badge of the result, time of the run; "Open session" when Clubmate still knows its session | header | iPhone, iPad |
| Rows "When", "Event", "Result"; the JSON of the run, always open | body | iPhone, iPad |
| Back goes to the page from which the run was opened | bar | iPhone, iPad |
| The trigger was deleted or the run is no longer in its history: "Not Found" | page | iPhone, iPad |
| "Sort" menu; a choice gives the alert "Couldn't Do That" | above the table | iPhone, iPad |
| **Help page "How triggers work"** | | |
| Shown first when there are no triggers | page | iPhone, iPad |
| "Ask an agent to add one" (primary): starts a session with the title "New trigger" | header | iPhone, iPad |
| Caption "Can wait for · ↩ asks an agent for a trigger on the selected event" | page | iPhone, iPad |
| Table Event, Filter by, Yours, with "Ask an agent" in each row; 18 events in the groups Agents, Notifications, Your events, Graphs, Git, Secrets, Projects, Backlog, Docs, Review | page | iPhone, iPad |
| "Sort" menu above that table; a choice does nothing | page | iPhone, iPad |
| Facts: Can do, Only from now, Owner, Loops, Overlap | page | iPhone, iPad |
| **Keys** | | |
| ⌘R Run now, P Pause / Resume, G Open graph, ⌘⌫ Delete, ⌘N Ask an agent are in the tree, but no device binds them | page | none |
| **States** | | |
| Empty: only the row "How triggers work" | list | iPhone, iPad |
| Loading: spinner | page | iPhone, iPad |
| The plugin refuses the page: "Can't Load Triggers", the reason, "Try Again"; the app also tries again by itself. With a kept page the page stays under "Can't Load Triggers · ‹reason›" | page | iPhone, iPad |
| Plugin stopped: "Triggers stopped", the last error, "Restart" over the kept page; with no copy the same words in the middle of the page | page | iPhone, iPad |
| "Run now" while a run is in flight: alert "Couldn't Do That", "trigger “‹name›” is already running". No sign of the running run on the page | alert | iPhone, iPad |
| Loop guard: the trigger is paused with "fired 10 times in 1m0s; paused to stop a loop" | list row, "Paused" row | iPhone, iPad |
| Offline: the kept page stays, also after a restart, with "Offline · as of ‹time›"; a destructive action is grey with "Can't ‹verb› — ‹computer› is offline · as of ‹time›", any other one is not queued and gives the same words in an alert; a page with no copy says "Page Not Saved on This iPhone" with "Try Again" | page | iPhone, iPad |
| **Outside the screen** | | |
| Notification "Trigger paused" with the error | notifications, inbox | all |
| A trigger with no owner and no graph: "Trigger failed: …" | notifications, inbox | all |
| Commands for agents only (add, update, pause, resume, delete, list, show, emit) | agent tools | — |
| No badge and no status bar item | — | all |

## Where the view state lives

The server keeps no view state of Triggers. The open trigger is the route `triggers.trigger {id}`, and each action acts on the trigger of its route. Open JSON, the picked run, folded groups and the kept pages are on the device, each device has its own.

There are no forms, so there are no drafts.

## Does nothing or is missing on the phone

- "Drawn on the Mac" is false here: the Mac has no Triggers screen, so nobody can see the diagram and the lanes.
- "Open graph" shows the graph only on the Mac. The phone gets no reply and does not move (`plugins/triggers/main.go:403-417`).
- The Agent button sends its action with no value and the plugin drops it with no message (`plugins/triggers/main.go:333-336`).
- "Sort" on the runs table gives an error; "Sort" on the help table does nothing.
- "Ask an agent" on the help page starts the session, but the reply has nothing that the phone can open. The session shows in Agents.
- No "Ask an agent" on the trigger page, though a trigger can be changed only by an agent. The Mac has it only in the dialog for a background trigger.
- No keys on an iPad with a keyboard.
