# Hooks, Mac

Source: `plugins/hooks/{view,edit,screen,list,commands,actions,local,events}.go`, `plugins/hooks/plugin.json`, `docs/hooks.md`, `docs/shortcuts.md`. Checked the event list and New hook sheet in the Mac test app. The other states below come from the code. Routes: `hooks.list` (list, event and card on one page), `hooks.edit` (form).

‹…› is a value. The iPhone and the iPad do not have this section (`phone: false`), and each of its commands and pages is refused to a device that is not this Mac.

## List

| Today | Place |
|---|---|
| Open Hooks | Settings → Workspace → Automation → Hooks |
| Change project, search, event or hook | The window keeps the parameters of `hooks.list`. New hook uses the current project and event. Closing the edit sheet returns to this list. |
| "Search hooks": filters by event name, matcher, text, path, source, kind | top of the sidebar |
| "Project ‹folder›"; a choice when the workspace has more than one folder; "This workspace has no project folder." | under the search |
| **Scripts that changed**: card "Needs trust ‹n›"; a row "Script changed · this Mac · ‹event›" or ".clubmate/ changed · ‹folder› · ‹files›", each with "Allow…" | under the project |
| Groups "Claude Code" and "Clubmate" with "‹n› hooks"; they fold | tree |
| A row for each event with the number of its hooks; faint with none; "● ‹n›" in amber when a hook of it needs trust | tree |
| A group with no match of the search is left out | tree |

## Event

| Today | Place |
|---|---|
| Errors of files that did not parse or a plugin that did not answer, in red | above all |
| Name of the event, one sentence on when it runs, "New hook" (⌘N) | header |
| "Hooks are off in ‹sources› settings (disableAllHooks)." | under the header |
| Card "‹file› changed since you allowed it. Until you allow it, it does not run." or "The script of this Mac changed since you saved it. …", "Allow…" | under the header |
| Claude Code event: table On, Matcher, Runs, From, Timeout, in the groups "Yours · edit here" and "Set elsewhere · read-only"; "No hooks of yours here.", "None from plugins, managed settings or Clubmate." | main part |
| Clubmate event: table On, Does, What, From, Last run; "needs trust" in the row, its "Allow…" is on the card above and in the card of the hook; "not run yet", "paused", "—" | main part |
| Mark: ● on, ○ off, 🔒 read-only, ▲ needs trust | first column |
| **No hook**: "No hook on ‹event›." with a hint, "New hook" | main part |
| **No match**: "No hook on “‹event›” matches “‹text›”." | main part |
| **Nothing picked, no hook of yours**: "No hooks of yours yet." and the events of Clubmate's own hooks, "New hook" (⌘N) | main part |
| At first the first event with a hook of yours is picked | – |

## Card of the picked hook

| Today | Place |
|---|---|
| "From", "Does" or "Runs", "Matcher", "Timeout", "File", "Also in", "Last run", "Output" of a failed run, "Note" for a script with an old name | under the table |
| "Set by Clubmate", "Set by a Claude Code plugin", "Set by managed settings", "A file in the repo: change it there" | card |
| "This hook is off. Turn it on to edit it.", "Edit it in the file." | card |
| "Allow…" | buttons, first; only when it needs trust |
| "Edit" (E); off for a hook that is off or that is not editable here | buttons |
| "Turn off" / "Turn on" (P) | buttons |
| "Open in ‹editor›"; "Reveal in Finder" (⇧⌘R) | buttons, with a file |
| "Delete" (⌘⌫): "Delete this hook from ‹path›?", "Delete this action?" | buttons, last |

## Turn off a hook that is in git

| Today | Place |
|---|---|
| "Turn off in ‹folder›/settings.json?", "Your team loses this hook when you commit the change.", "in git", the line that goes | question at the button "Turn off" |
| "Cancel", "Turn off" (⌘↩) | question |

## Form

| Today | Place |
|---|---|
| "New hook" or "Edit hook", name of the event | header |
| Claude Code: "Event", "Matcher" (only when the event takes one), "Does" (Command, Prompt), "Command" or "Prompt", "Timeout", "Save to" (user, project, local; fixed in an edit), "in git" for project | fields |
| Clubmate: "Event", "Does" (Script, Action; fixed in an edit); "Lives in" and "Script"; or "Action" (Prompt an agent, Start a session, Notify), "Session" and "Text" | fields |
| An event that waits for the answer of the script takes no action | fields |
| Claude Code: the line that goes, and the line that comes while the user types. Clubmate, in an edit: "Now" and the text as it is | beside the fields |
| Error in red: "Type a command.", "Timeout: type a number of seconds, or leave it empty." and others; the text stays | under the fields |
| "Writes to ‹file›", "Cancel", "Save to ‹source›" or "Save" (⌘↩) | foot |
| "New hook" in ⌘K opens the form too | palette |

## Where the state lives

| State | Where |
|---|---|
| Search, picked event and hook, project | params of `hooks.list`: each window has its own |
| Folded groups, typed form, the question "Turn off in" | the client |
| Hooks | settings files of Claude Code, `.clubmate/` of the repo, folder of the plugin, triggers |
| Hooks that are off | storage of the plugin, `off/<id>` |
| What a press is about | in the press: hook, project and the version of the hook that was on screen; another version is refused: "this hook changed", or, for a hook of a settings file, "This hook changed or was removed in another place, so nothing was changed: cancel and open it again." |
