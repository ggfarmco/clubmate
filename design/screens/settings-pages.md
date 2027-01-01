# Settings pages of plugins: Editors, Voice, Keep Awake, Speed data, Mac; People of a workspace

Source: `plugins/editors/settings_view.go`, `plugins/voice/settings.go`, `plugins/awake/view.go`, `plugins/metrics/view.go` and their `plugin.json`. Checked the initial Code and terminal, Voice, Keep Awake and Privacy pages in the Mac test app. The other states below come from the code. Secrets has its own passport, `secrets.md`. The pages are not on the iPhone and the iPad: those have their own controls for voice and Keep Awake.

‹…› is a value. Each control saves at once; there is no Save button.

## Editors (Settings › Code and terminal)

| Today | Place |
|---|---|
| "Open files in": the editors found on this Mac, Neovim among them, "Custom command". Neovim is the choice until the user picks another one | first card |
| Line under it. Neovim: "Files open in a Clubmate terminal with your Neovim settings."; another editor or an own command: where files open, and that Clubmate can't see its unsaved changes, or that an unsaved file there stops a branch switch when it is connected | first card |
| "Choose an editor" when nothing is picked; "‹name› is not on this Mac any more. Choose another editor." **Neovim is missing**: "Neovim was not found.", "Install it or choose another editor." in amber; the choice stays | first card |
| Custom command: "File command" with the fields it may use, or the reason why it does not work in red | first card |
| "Runs in": Clubmate terminal, Its own window; "‹name› needs a terminal. Set Runs in to Clubmate terminal." | first card |
| "Command from an agent", "Ask an agent": a new session in the workspace that this device shows, refused when it shows none or two; only when the command does not work | both cards |
| Line under it. Neovim: "Full diff opens there too, in a Clubmate terminal. You can comment on lines, and Clubmate counts the files you viewed."; a command: "… No comments on lines, no count of viewed files. Write comments in the chat."; none: "No command is chosen, so Full diff and the review buttons are hidden. Choose one to show them." | second card |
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
| "‹workspace› on ‹computer›", "Invite"; the same when nobody was invited | head of the list |
| "‹name› on ‹device›", "Requests access to ‹workspace› on ‹computer› · ‹preset›", "Review code" | amber card for each waiting request |
| The owner: "You", "Owner · All workspaces on ‹computer›"; under it this computer ("This Mac" on that Mac, "Host Mac" or "Host server" elsewhere, no dot) and each own device. It opens no page | first row of the list, always |
| The owner for an admin: "‹computer› owner", "Connected" or "Not connected", no devices | first row of the list |
| "‹name› @‹handle›", "‹preset› · Modified · Ask about: ‹text›"; "(you)" at an admin's own row; "Not connected" at the name of a person with no device. Connected people first, then by handle; the order stays while the page is open | list |
| A device of a person: symbol, name, a dot with "Connected" (green), "Last seen ‹time› ago" or "Never connected"; under the name when it does not fit beside it | line under the person |
| A press on an own device or on this computer opens Connections at that device; chevron, tooltip "Open ‹device› in Connections". Only on the Mac that has the workspace; elsewhere the line has no chevron | line under "You" |
| "Find a person" from 8 people, the owner counted | over the list |
| "Open invitations": "‹name› @‹handle›", "‹preset› · one use · made ‹time› ago" or "Too old", "Take back" | under the list |
| Name, handle, preset, Ask about, "Edit access"; "Across ‹workspace›", "Boards" (for an admin also "‹1› board outside this list – ‹rights›"), "Devices"; "Remove from ‹workspace›" | page of a person |
| The reason in place of Edit and Remove when this admin may not change the person | page of a person |
| "Remove ‹name› from ‹workspace›?": what ends, what comes to you, what Clubmate cannot take back | question before the removal |
| "Let ‹name› join ‹workspace›?", the rights, the warning about agents, "Ask ‹name› to read the code aloud on a call. …", the code of 12 characters, "Refuse", "Codes match · Allow" | page of a request |
| The two forms "New invitation" and "Edit access" | own table below |
| "The invitation is copied. It works once, for 24 h." | status line of the Mac |

### New invitation and Edit access (Mac, iPhone, iPad)

Source: `plugins/remote/people_view.go` (`inviteForm`, `editForm`), `rules_people_page.go`, `people_page.go`; the frame: `FramedForm.swift`, `FoldRow.swift` (Mac), `ScreenForm.swift`, `FormRows.swift` (iPhone, iPad). Looked at in a test app and in the simulators of an iPhone and an iPad with 8 boards, light and dark, at the normal font and at large text.

| Today | Place |
|---|---|
| Mac: a sheet 560 wide over Settings, whose window is always 800 × 600. It opens at the start with the cursor in Name. The rows scroll between the title and the buttons, which are always in sight; a scroll bar shows while rows are hidden, and then the title has a rule under it | sheet |
| iPhone, iPad: a large sheet. The title and "Cancel" are in the bar, the note and the buttons at the bottom edge, over the keyboard too | sheet |
| Icon (Mac) and "New invitation" or "Edit access"; the name of the person beside it (under it on the iPhone and the iPad) once its field scrolled away | title |
| "For": "A new person", then "‹name› @‹handle›" of each person known on this computer without access here, then (owner only) of each person of this workspace. Only in an invitation, and only when there is somebody to list | menu |
| "Name" (1 to 60 characters), "Handle" (2 to 24 Latin letters, digits, - or _), "Ask about" (at most 200, may be empty); "Visible to people and agents in ‹workspace›." | label beside the field; over it with large text on the iPhone |
| **For a known person without access here**: no Name, Handle, Ask about; the rights are there | – |
| **For a person of this workspace**: "This invitation adds one more device. The access stays as it is." in place of the rights | – |
| "Role": Observer (at first), Participant, Developer, all in sight; "Modified" beside them when the ticks differ from the role | segments; rows with a check mark with large text on the iPhone |
| "Can view cards only.", "Can read code, run agents, merge changes and edit workflows." and so on: what the role gives. With a change by hand a line for each difference in its place: "Merge changes is off.", "Run agents is on." With Selected boards also "Choose permissions for each board below." | under Role |
| "Across ‹workspace›": Read code and sessions, Run agents, Merge changes, Manage people and settings | ticks in two columns (Mac), a card of switches (iPhone, iPad) |
| "Agents run commands. Through them, this person can read and change everything your account can, including keys and other people’s sessions." | under Run agents on the iPhone and the iPad, under the ticks on the Mac, while it is on |
| "Boards": All boards, Selected boards, both in sight | segments, or rows with large text |
| **All boards**: "Includes future boards"; View cards, Post and decide, Edit the workflow; the last two are off and dim without View cards | under Boards |
| Observer = View cards. Participant = View cards, Post and decide. Developer = all except Manage people and settings. A changed role shows its own ticks; the ticks of the other role are kept while the form is open | – |
| **Selected boards**: "Access to ‹3› of ‹8› boards." or "No board access yet.", then "No access to future boards." or "Other and future boards: ‹rights›."; a row for each board with "No access", or its rights in words, and "Modified" when they are not those of the role. A press opens the row with its three ticks. In a new invitation every board starts with nothing ticked | under Boards |
| **Boards outside this list**: "‹2› boards keep ‹rights›.": the boards that this admin does not see, and the boards that are gone. Only in Edit access, with Selected boards. When they can not be checked: "Clubmate can’t check these boards now, so Selected boards can’t be saved. Try again, or choose All boards." | under the boards |
| **Selected boards, no board**: "There is no board yet. Choose All boards to give access to the first one.", or "You have no board access to give." | under Boards |
| **Boards not read**: no Boards choice. "The boards could not be loaded. On every board, including future boards, this person can ‹…›." In Edit access: "The boards could not be loaded. Board permissions will stay the same." and the saved rights in words. A press that needs the list is refused: "The boards could not be loaded. Try again." | under Boards |
| **An admin who is not the owner**: only the rights that the core lets them give; a right that the person has already is also shown. A change from All boards to Selected boards leaves the boards that they do not see as they are, and the form counts them. When these boards changed while the form was open, Save is refused: "Nothing is saved: the boards changed while this form was open. Look at the boards again, then save." | – |
| "One use · 24 h", "Send by chat. Only you can approve the request." | over the buttons, always in sight; only in an invitation |
| "Cancel", "Show QR", "Copy invitation" (primary); in Edit access "Cancel", "Save changes" (primary) | foot |
| **Copy invitation, taken**: the form closes, the link is copied; on the iPhone and the iPad with no word | – |
| **Show QR, taken**: "Scan with Clubmate", the code, "One use · 24 h. Only you can approve the request.", "Done". Then the form closes. An alert on the Mac, a sheet on the iPhone and the iPad. "The QR code could not be made. Copy the invitation instead." | over the form |
| **Any of the three buttons, refused**: the form stays with all that was typed. A reason about Name, Handle or Ask about is red under that field, which takes the cursor; every other reason is red over the buttons. It goes when a field changes or with the next press | at the field, or in the foot |
| Reasons: the three length rules above; "@‹handle› is already in use."; "This workspace has 20 open invitations. Take one back first."; "You can give only the rights that you have."; "The boards could not be loaded. Try again."; no address that another computer can reach; "this was changed in the meantime. Close the form and look at it again" (Edit access) | – |
| "Permission changes": one entry for each place ("Across ‹workspace›", "All boards", a board): "Turn on Run agents, Merge changes.", "Turn off View cards."; "Future boards": "‹name› will not see boards that are made later." Not there without a change. A change of name, handle, Ask about or of the role alone has no entry | last part of Edit access |
| **The person can no longer be changed**: the reason and "Close" | in place of Edit access |

## Where the state lives

| State | Where |
|---|---|
| The settings | storage of each plugin |
| The ElevenLabs key | Keychain, or Secrets in a release build |
| Which group is folded | the app |
| The people, their access and the invitations | the core (`internal/people`) |
| What is typed or ticked in a form of People, and which boards are open | the client, until Save or Copy invitation; the open boards only while the form is open |
| Find a plugin page | The Mac uses the settings screen in the plugin manifest. Search reads the same rows as the page. A form can open over the page with its own parameters. |
| The page itself | each window has its own screen (`editors.settings`, `voice.settings`, `awake.settings`, `metrics.settings`); a control sends the value it shows, and a change made in one window shows in the others |
| A typed ElevenLabs key | only the field, until it is saved through a secret action; no tree, log or copy on a device has it |
