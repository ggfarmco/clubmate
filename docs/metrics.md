# Speed

The Mac app times its own start, the screens and sessions you open, clicks and keys, and writes one file for each UTC day. The `metrics` plugin ("Speed") reads these files. For a Mac whose user asked for it, it keeps a wiki page that shows what became slower or faster.

## What the app measures

The names are fixed in `pkg/metrics/actions.json`; a Swift test compares the app's list with it.

| Name | From | To |
|---|---|---|
| `start.window.first`, `.cold`, `.warm` | process start | end of the first main-thread pass with a window |
| `start.content.first`, `.cold`, `.warm` | process start | the first pass in which the workspace is ready and the main slot has a tree |
| `screen.<plugin>.kept` | click or key | end of the pass that changed the screen, when its tree was already there |
| `screen.<plugin>.local` | click or key | end of the same pass, when there was no tree yet: the frame only |
| `screen.<plugin>.content` | click or key | end of the pass in which the tree came; only after `.local` |
| `session.switch.*`, `session.new.*`, `session.jump.*`, `workspace.switch.*` | the same three | the same |
| `<open>.left`, `<open>.timeout` | a count, no time | you left after 2 s or more; no content in 60 s |
| `palette.open.local` | ⌘K | end of the pass |
| `input` | each click and key | end of the pass |
| `type` | a key without ⌘ or ⌃ in an editable text field | end of the pass |
| `hang` | the run loop wakes | end of a pass of 250 ms or more, also without input |

- `first` is the first start of an app version on this Mac, `cold` a start that also launched or replaced the core, `warm` a start with the core already running.
- `<plugin>` is a built-in plugin id; any other is `other`.
- `session.jump.*` is an open whose target the core names after the key (Needs you, the next session). Its time includes that answer.
- An action opens only from a user input, so a screen that the app restores or an agent changes is not measured.
- Not measured: a click on a notification or an inbox row, a command that changes the screen some time after the key, a menu bar item picked with the mouse, and a click in a native control that runs its own mouse loop.

## Day files

`<state>/speed/<UTC day>.json`, written by the app only: at most once a minute when there is new data, and at quit. A crash loses at most a minute. Files older than 90 days are deleted. A dev build and each test app have their own state folder.

```json
{"v": 1, "day": "2026-12-20", "rows": [
  {"version": "0.0.176", "action": "session.switch.content", "level": 1, "buckets": {"52": 14, "53": 9}},
  {"version": "0.0.176", "action": "screen.backlog.left", "level": 1, "count": 2}]}
```

- `buckets` is a histogram: a time of `ms` milliseconds is in bucket `ceil(8 * log2(ms))`, 0 to 136. A bucket is 9% wide.
- `level` is the load of the Mac in that minute: 0 = load average below 0.7 per core, 1 = below 3, 2 = 3 or more, 3 = Low Power Mode or a serious thermal state.
- A day file, a document or a log line never holds a text, a key name, a path, a project, session or Mac name, a time of day or the order of actions.
- `v`, names and fields are only added. A reader skips a day with another `v`, a damaged file and a file whose `day` is not its name.

## The report

Off by default; there is no switch for it. Turn it on in a terminal:

```
clubmate command run metrics.report.set --args '{"path": "speed.md", "workspace": "<id or name>"}'
clubmate command run metrics.report.off
```

| id | args | result |
|---|---|---|
| `metrics.report.set` (hidden, user only) | `path` (a `.md` page inside the wiki), `workspace` (id or name) | `{page?, state}`; writes the page at once when a day of use has closed. It fails, and the report stays as it was, when the workspace is not there or the path holds another page. A new path or workspace starts a new report, and the old page becomes an ordinary page |
| `metrics.report.off` (hidden, user only) | | `{}`; no more reports or notifications, and the page stays as an ordinary page. The app goes on measuring |

An agent, another plugin and a call that names a session are refused, as for each command of this plugin.

- The plugin looks at its start and each 10 minutes. A UTC day is closed at 02:10 UTC of the next day. A report covers all closed days after the last one, in order, and writes one page. A day without clicks or keys is not a day of use.
- A page that cannot be written changes nothing else: the reason is stored, and the next try is an hour later.
- Page order: summary, App start, a section for each change, Sessions and input, Screens, Week by week, Freezes and waits, Other Macs, Slowest 5%, the rule.
- The page belongs to the plugin: see [Wiki § Pages a plugin writes](wiki.md#pages-a-plugin-writes).

### When it names a change

The rule is in `plugins/metrics/rule.go`.

- It compares the last 3 days of use with the 7 before them, and with the days 28 to 35 back, inside one load level. The median needs 50 samples in each window, the slowest 5% needs 200. Nothing is named before day 31. A new session can take up to 7 days for its 50 samples.
- A change must reach 20% and 10 ms, and five times the usual variation of this Mac.
- It ends when it is under 20% or 10 ms; a slowdown that ended stays on the page for 7 reports. After 30 days of use a change leaves the page.
- App starts: the last 30 against the 30 before, for each kind, all load levels together.

### The notification

One quiet notification for a slowdown that holds in three reports, and only for `session.switch.kept`, `session.switch.content`, `session.new.local` and `input`. A click opens the page. Nothing is sent for "faster". A slowdown that comes back after it was gone can notify again. A new session needs about 15 sessions a day opened by hand to reach the numbers.

The plugin keeps the page id, the last reported day, the open and past changes and whether it told you in its storage, so a restart repeats no notification.

## Sharing

Off by default. The switch is in Settings › Privacy, and only the user can turn it. What goes out, in the user's words: [Clubmate for Mac privacy policy](privacy-mac.md); a change here changes that page too.

| id | args | result |
|---|---|---|
| `metrics.consent` (hidden, user only) | `kind` (`speed`), `on` | `{}` |
| `metrics.preview` (hidden, user only) | `day?` (UTC, one of the last 30) | `{document}`: the body of the request, byte for byte; without `day` the latest closed day. While sharing is off the id in it is `example` |

- **On** makes a random 128-bit id and stores the first day to send: tomorrow in UTC. So a day from before the consent never leaves the Mac.
- **Off** stops the sender in memory and cancels a request in progress, then deletes the id. If the id cannot be deleted, the command fails, the switch stays on with the error, and nothing is sent until you turn it off again or Clubmate restarts.
- On again makes a new id, so the server cannot join the two.
- The sender runs once an hour. A day can go from 01:00 UTC of the next day. It sends each closed day of the last 30 that was not sent yet or that changed since, one at a time: `PUT <relay>/v1/metrics/speed/<day>` ([Push relay § Speed days](push-relay.md#speed-days)). The same day again replaces the document.
- `204`: the day is done. `400` or `413`: not again until Clubmate has another version. Any other answer, or none, ends the round; the next is an hour later.
- Only a release build with a version sends. A test app sends only to `CLUBMATE_RELAY_URL`.
- A name that is not in `actions.json` is left out.

```json
{"v": 1, "id": "<32 hex>", "os": "27", "chip": "m5", "rows": [
  {"version": "0.0.176", "action": "session.switch.content", "level": 1, "buckets": {"52": 14, "53": 9}}]}
```

`os` is the major version of macOS, `chip` the generation only (`m5`, `intel`, `other`).

### Settings › Privacy

The screen `metrics.settings` (`plugins/metrics/view.go`), drawn from memory only.

- **Send speed data:** the switch and one line of state: off, when the first day goes, when the last day went, how many days wait since when, or what was not saved.
- **What is sent**, a fold: the five facts.
- **Daily data**, a fold: the latest closed day in a box of 10 lines with Show all (at most 400 lines), and Copy preview with the whole text. Its text is the body of the request, byte for byte, once sharing is on; before that the id in it is `example`.
- **Speed report:** only while the report is on: when it was updated, how many actions are slower or faster, and Open, which shows the page in its workspace (`button.openPage`).
- A development build shows that it can't send and has no switch.

### Other Macs in the report

On a Mac with a [report inbox](remote.md#fetching-on-the-dev-mac) the report also reads the documents of the last 10 closed days (`remote.metrics-read`). Each Mac is compared with itself: its last 3 days with the 7 before, inside one load level, 50 samples in each. A row shows the median change and needs 5 Macs; your own Mac is not one of them. Anyone can send false documents, so the section says "Not verified" and never starts a notification. Without an inbox, or when it does not answer, the section says that the data of other Macs could not be read.
