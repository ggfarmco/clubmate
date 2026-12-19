---
name: design-round
description: Use when a Clubmate task needs the designer — a round with Claude Design through Chrome, an Artifact round, design directions or boards to pick from — or when an orchestrator must get the user's ruling on design directions.
---

# Design round

1. The conversation with the designer runs in its own child session (`agents_new`, `kind: spike` or `ui-check`). The orchestrator never drives the designer chat itself, so its context stays free of the chat.
2. The child hands back: the question, its pick, and the paths of the round page and the boards.
3. The orchestrator asks the user in one ask doc (`agents_ask_doc`) with a `<cm-board>` per direction. Never a card with a path: the user must see the boards to rule.
4. The orchestrator passes the user's ruling back to the child with `agents_answer`, word for word.
