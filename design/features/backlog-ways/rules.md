# The top of a backlog task and its three ways (A)

Decided 21 Dec 2026 by the user (card #8 of the board "Борда"): direction **A**. B (the ways as cards) and C (small changes of today's page) were rejected.

The pictures were drawn as screens, so there are no `.dc.html` boards. They are on the user's Mac in the main checkout, not in git: `build/factory-design/card-8/final.html` (the page the user approved), the frames `r2/A-*.png` (Mac 1280 and 640, iPhone, iPad, light and dark) and `r2-codex/`. To see today's build: `scripts/test-app.sh` on the Mac, and on a simulator the fixtures of `design/system/companion/capture.md` § `-ways YES`.

## The order of the page

1. Title, with the number and "saved" as muted meta.
2. One line that says who has the task. No line while nobody works on it. Amber only when the task waits for the user.
3. The ways on: buttons with an icon, a word and the key. One is filled. Done, Won't do and ••• stay at the right end.
4. The properties: plain text. The frame comes with the pointer or the focus, so a property never looks like an action.
5. The description, the links, the attachments, the owner lanes.

## The ways

The Go plugin decides which ways a task has, their words and their order (`docs/backlog.md` § What a task offers). A client draws the list and never derives it.

- **Start agent** is the default: ⌘↩, then ↩.
- **Discuss first…** (T): the agent reads, asks and proposes; no file changes. The result goes above the user's text under "Agreed on ‹date›". The user's text stays whole.
- **Send to board…** (F): only when the Factory is on and has a board; else no word about boards is on the page. The form says what goes with the task, and in the text ink (not muted) when the description is cut.
- A discussion, a board and a working agent each replace the main way with "Open …", and each has a way back.
- A way that loses work or ends something asks first; its button names the act ("End discussion", "Stop and return").
- With several boards and long names the first step goes under the name, so that neither is cut.
- After the agreement the chat offers the same ways above the composer. It never takes the typed text or the focus.

## Phone and iPad

- iPhone: the main way is a wide button; the other ways are rows with one short line under each; Done and Won't do are in the menu.
- iPad: the ways are on one line, then two, then a column, by the width.
- While the user types on the on-screen keyboard, the card of the agreement in the chat is one line, so the composer stays in view.
- A phone with an older Mac shows the buttons that it had before.

## Where the build differs from the pictures

| Pictures | Build | Why |
|---|---|---|
| Edit in the line of the description's heading | Edit (E) on its own line above it | The document node has no heading slot |
| A board glyph | SF `rectangle.split.3x1` | The glyph the Factory uses everywhere |
| "See changes" as an accent link in the chat | A ghost button in the text ink | One filled button in the card |
| The chat of a discussion is titled "Discuss #N" | It has the task's title | The session keeps its title when the work starts in it |
| iPad, agreed: one row | Two rows | Four ways do not fit beside the sidebar |
| No line under the agreed text, a date with no year | A rule and "Agreed on 22 Dec 2026" | The agreed text is a part of the description, and the rule shows where the user's own text starts |
| The picked board has a tint | Only the mark is filled | The form's radio rows look like this everywhere |
| No effort in the Discuss sheet | The sheet has Effort when the agent has several | Same choices as Start agent |
| No way back for a card that ended | "Bring back" on the card's page | A task returned or closed by mistake had no way back to its card |
| "Analyst" as the first step, always | "Analyst · the board is off" while the board is off | Nothing takes the card then, and the user must see why |

Resizing the window closes an open popover.
