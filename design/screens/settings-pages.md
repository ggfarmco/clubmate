# Settings pages of plugins: Editors, Voice, Keep Awake, Speed data, Mac

Source: `plugins/editors/settings_view.go`, `plugins/voice/settings.go`, `plugins/awake/view.go`, `plugins/metrics/view.go` and their `plugin.json`. Checked the initial Code and terminal, Voice, Keep Awake and Privacy pages in the Mac test app. The other states below come from the code. Secrets has its own passport, `secrets.md`. The pages are not on the iPhone and the iPad: those have their own controls for voice and Keep Awake.

‹…› is a value. Each control saves at once; there is no Save button.

## Editors (Settings › Code and terminal)

| Today | Place |
|---|---|
| "Open files in": Neovim, the editors of this Mac, "Custom command…"; a line on what that means | first card |
| "Choose an editor" when nothing is picked; "‹name› is not on this Mac any more. Choose another editor." | first card |
| Custom command: "File command" with the fields it may use, or the reason why it does not work in red | first card |
| "Runs in": Clubmate terminal, Its own window; "‹name› needs a terminal. Set Runs in to Clubmate terminal." | first card |
| "Command from an agent", "Ask an agent": a new session in the workspace that this device shows, refused when it shows none or two; only when the command does not work | both cards |
| "Open reviews in", "Review command", "‹name› doesn’t get the changes to review. …" | second card |

## Voice

| Today | Place |
|---|---|
| "Voice input", with a note when the Claude command is missing | first card |
| "Microphone", "Agent's voice" (Local voice, ElevenLabs voices, "paid plan"), "Speech speed" | first card |
| "When to send": "Send dictation at once", "End of phrase" (Automatic, ⌥Space only), "Send after" with an example line | group that folds |
| "While the agent works": "Spoken updates", "Interrupt by voice on speakers", "Voice mode sounds" | group that folds |
| "Recognition and privacy": "Model", "ElevenLabs key" (hidden field: "Paste an ElevenLabs key" or "Key stored · type a new one to replace it"), "Keep turn recordings", "Privacy" | group that folds |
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

## Where the state lives

| State | Where |
|---|---|
| The settings | storage of each plugin |
| The ElevenLabs key | Keychain, or Secrets in a release build |
| Which group is folded | the app |
| Find a plugin page | The Mac uses the settings screen in the plugin manifest. Search reads the same rows as the page. A form can open over the page with its own parameters. |
| The page itself | each window has its own screen (`editors.settings`, `voice.settings`, `awake.settings`, `metrics.settings`); a control sends the value it shows, and a change made in one window shows in the others |
| A typed ElevenLabs key | only the field, until it is saved through a secret action; no tree, log or copy on a device has it |
