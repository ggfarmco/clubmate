# Settings pages of plugins: Editors, Voice, Keep Awake, Speed data, Mac; People of a workspace

Source: `plugins/editors/settings_view.go`, `plugins/voice/settings.go`, `plugins/awake/view.go`, `plugins/metrics/view.go` and their `plugin.json`. Checked the initial Code and terminal, Voice, Keep Awake and Privacy pages in the Mac test app. The other states below come from the code. Secrets has its own passport, `secrets.md`. The pages are not on the iPhone and the iPad: those have their own controls for voice and Keep Awake.

‹…› is a value. Each control saves at once; there is no Save button.

## Editors (Settings › Code and terminal)

| Today | Place |
|---|---|
| "Open files in": Neovim, the editors of this Mac, "Custom command"; a line on what that means | first card |
| "Choose an editor" when nothing is picked; "‹name› is not on this Mac any more. Choose another editor." | first card |
| Custom command: "File command" with the fields it may use, or the reason why it does not work in red | first card |
| "Runs in": Clubmate terminal, Its own window; "‹name› needs a terminal. Set Runs in to Clubmate terminal." | first card |
| "Command from an agent", "Ask an agent": a new session in the workspace that this device shows, refused when it shows none or two; only when the command does not work | both cards |
| "Open reviews in", "Review command", "‹name› doesn’t get the changes to review. …" | second card |

## Voice

Turning Voice input off hides no row. Every value stays stored.

**With "Dictation only" on** these are absent: "Agent's voice", "Speech speed", "End of phrase", "Send after", "While the agent works", "Keep turn recordings". Their values come back when it goes off.

| Today | Place |
|---|---|
| "Voice input", switch, off by default. "Hold ⌥Space or click the mic in the status bar to talk."; with Dictation only "In a text field, hold ⌥Space or click the mic in the status bar to dictate." | first card |
| "Dictation only", switch, off by default. "Turns off voice mode and the voice assistant on this Mac, even when you use it from an iPhone or iPad." It stops what runs, a dictation goes on | first card, under Voice input |
| "Dictation cleanup": "‹Codex› edits the text. If it takes over 3 s, Clubmate inserts the original words.", or why it can't now and "Your original words will be inserted."; the button "Agent roles" opens Settings › Agents with that group open | first card |
| "Microphone", menu: System default and each connected microphone. For dictation, the assistant and voice mode | first card |
| "Agent's voice", menu: Local voice, ElevenLabs voices ("paid plan"). "Speaks on this Mac, without a network." or "The text of spoken answers goes to ElevenLabs." | first card |
| "Speech speed": 1×, 1.25×, 1.5× | first card |
| "When to send", folded. At the right: "Dictation immediately" or "Dictation waits for you", then "Voice mode after ‹1› s" or "Voice mode on ⌥Space" (not with Dictation only) | group |
| "Send dictation at once", switch. "In a message field, stopping dictation sends the message." or "The text goes into the message field, and you send it yourself." | When to send |
| "End of phrase": Automatic, ⌥Space only. "In voice mode, a pause ends a phrase if it sounds complete." or "In voice mode, a phrase goes only when you press ⌥Space." | When to send |
| "Send after": 0.5 s, 1 s, 1.5 s; under it "You speak → ‹1› s to go on → Sent to the agent". No example with ⌥Space only | When to send |
| "While the agent works", folded. At the right: "Says what it does", "Sounds on", "Interrupt by voice" (only when nothing else is on) or "Off" | group |
| "Spoken updates": Says what it does, Sounds only. "A short line about what the agent is about to do." | While the agent works |
| "Interrupt by voice on speakers", switch. "Turn it off if the agent interrupts itself. ⌥Space always interrupts." | While the agent works |
| "Voice mode sounds", switch. "Soft sounds: prompt sent, reply ready, asleep, error." | While the agent works |
| "Recognition and privacy", folded. At the right: "‹model› · No recordings saved" or "‹model› · Recordings saved"; with Dictation only the model alone | group |
| "Model", menu of five, each with its own caption; marks "2.2 GB download", "cloud" | Recognition and privacy |
| "ElevenLabs key", hidden field: "Paste an ElevenLabs key" or "Key stored · type a new one to replace it". "With Scribe, audio and your dictionary's words go to ElevenLabs. With its voices, the text of spoken answers goes there too. The key needs access to Speech to Text, Text to Speech and to read voices." With Dictation only: "With Scribe, audio and your dictionary's words go to ElevenLabs. The key needs Speech to Text access." | Recognition and privacy |
| "Keep turn recordings", switch. "To tune the end of phrase. Nothing leaves this Mac." | Recognition and privacy |
| "Privacy", text only. "The microphone is open while voice is awake. With ‹model›, audio stays on this Mac." or "…, your speech goes to ElevenLabs." With Dictation only it starts "The microphone is open only while you dictate." | Recognition and privacy |
| A Scribe model or an ElevenLabs voice with no key: refused with the reason | – |
| An empty key removes the key; the model and the voice go back to the local ones | – |

## Keep Awake

| Today | Place |
|---|---|
| What holds the Mac awake now and why, a line for each hold; "Not kept awake" | top |
| "Off", "For ‹hours›" with "until ‹time›", "While agents work", "Until turned off" (⌥⌘A) | choices |
| "On battery too" under "While agents work", only on a laptop | choices |
| "Keep the screen on"; "Keep awake with the lid closed", only on a laptop | under the choices |

## Speed data (in Settings › Privacy)

| Today | Place |
|---|---|
| "Send speed data", what it sends, and its state: off, first upload, sent, refused, no answer, not saved | first card |
| **Not a release build**: "Speed data", "Development build" | first card |
| "What is sent": Actions, Device, Random ID, Never sent, Server | group that folds |
| "Daily data": the last day, "Copy preview", the text, "‹n› more lines"; "No full day of use yet" | group that folds |
| "Speed report": when it was updated, slower and faster, "Open"; only when the report is on | under the groups |
| "Privacy policy for Mac" | foot |

## People of a workspace (Mac, iPhone, iPad)

The way in on the Mac: Settings › ‹workspace› › "People", "Who can work here, their access and invitations", under Folders (`client/Clubmate/App/WorkspaceSettings.swift`). On the iPhone and the iPad: "People", the first row of More. Both show only when the computer gives this person the route. On the Mac a guest sees only the pages of the workspace that they may open.

Source: `plugins/remote/people_view.go`, route `remote.people`. One page for all three. Checked in the Mac test app and in the simulators of an iPhone and an iPad, light and dark.

| Today | Place |
|---|---|
| "No people yet", "Invite somebody to work in ‹workspace› from their own computer or phone.", "Invite" and nothing else | page with nobody |
| "‹workspace› on ‹computer›", "Invite" | head of the list |
| "‹name› on ‹device›", "Requests access to ‹workspace› on ‹computer› · ‹preset›", "Review code" | amber card for each waiting request |
| "‹name› @‹handle›", "‹preset› · Modified · Ask about: ‹text›", "Connected" with a green dot or "Not connected"; "(you)" at an admin's own row; "Find a person" from 8 people | list |
| "Open invitations": "‹name› @‹handle›", "‹preset› · one use · made ‹time› ago" or "Too old", "Take back" | under the list |
| Name, handle, preset, Ask about, "Edit access"; "Across ‹workspace›", "Boards", "Devices"; "Remove from ‹workspace›" | page of a person |
| The reason in place of Edit and Remove when this admin may not change the person | page of a person |
| "Remove ‹name› from ‹workspace›?": what ends, what comes to you, what Clubmate cannot take back | question before the removal |
| "Let ‹name› join ‹workspace›?", the rights, the warning about agents, "Ask ‹name› to read the code aloud on a call. …", the code of 12 characters, "Refuse", "Codes match · Allow" | page of a request |
| "New invitation": For (only when somebody is known here), Name, Handle, Ask about, Access (Observer, Participant, Developer) with "Modified", ticks "Across ‹workspace›" and "On every board", Boards (All, These), "Show QR", "Cancel", "Copy invitation" | form |
| "Edit access": the same without For and the QR code, a line for each change, "Cancel", "Save changes" | form |
| "Agents run commands. Through them, this person can read and change everything your account can, …" | under Run agents while it is on |
| "Scan with Clubmate", the QR code, "Done" | over the form |
| "The invitation is copied. It works once, for 24 h." | status line of the Mac |

## Where the state lives

| State | Where |
|---|---|
| The settings | storage of each plugin |
| The ElevenLabs key | Keychain, or Secrets in a release build |
| Which group is folded | the app |
| The people, their access and the invitations | the core (`internal/people`) |
| What is typed or ticked in a form of People | the client, until Save or Copy invitation |
| Find a plugin page | The Mac uses the settings screen in the plugin manifest. Search reads the same rows as the page. A form can open over the page with its own parameters. |
| The page itself | each window has its own screen (`editors.settings`, `voice.settings`, `awake.settings`, `metrics.settings`); a control sends the value it shows, and a change made in one window shows in the others |
| A typed ElevenLabs key | only the field, until it is saved through a secret action; no tree, log or copy on a device has it |
