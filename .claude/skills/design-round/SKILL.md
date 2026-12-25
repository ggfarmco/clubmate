---
name: design-round
description: Use when a Clubmate task needs a design — a new screen, a new pattern, something removed or moved, a round with Astra or with Claude Design through Chrome, design directions or boards to pick from — or when an orchestrator must get the user's ruling on design directions.
---

# Design round

Astra (Codex) draws, a Claude designer writes the passport first and checks the page last: `design/README.md` § How a design is made has the steps, what needs no yes, and what the page shows. A card on a Factory board has these steps already. Outside a board, the steps below run the same route. Claude Design through Chrome is only for when the user asks for it (`design/README.md` § Working with Claude Design).

1. The conversation with the designer runs in its own child session (`agents_new`, `kind: spike`; `agent: codex` for the drawing). The orchestrator never drives the designer chat itself, so its context stays free of the chat.
2. The child hands back: the question, its pick, and the paths of the round page and the boards.
3. The orchestrator asks the user in one ask doc (`agents_ask_doc`) with a `<cm-board>` per direction. Never a card with a path: the user must see the boards to rule.
4. The orchestrator passes the user's ruling back to the child with `agents_answer`, word for word.
