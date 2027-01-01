# The colour at the edge of a session row

1 Jan 2027. The user asked for a small gradient at the right of a session that shows its state, and for a way to see which sessions they opened and which not. Astra drew three directions; the user picked B, "only the gradient". `final.html` is the page they approved.

**The rule.** The gradient means "live or new to you". A quiet row has none.

| The session | Role | It goes |
|---|---|---|
| runs, or waits for its child sessions | `accent` | when the work ends |
| waits for you, in a list other than Needs you | `warning` | when you answer |
| failed, and you did not open it since | `danger` | when you open it; the word Failed stays |
| done, and you did not open it since | `success` | when you open it |
| done or failed and opened, idle, new, paused, closed | none | |

- **Unread**: the last turn of a top-level session ended, done or failed, while its chat was on no screen. To show the chat on the Mac, an iPhone or an iPad makes it read on all of them. A turn that you stopped is not unread. The next turn clears the mark.
- It moves no row, adds no group and changes no count.
- A row in Needs you has no gradient: its question is amber already.
- Child sessions are never unread, and a folded parent does not show that a child is done. There is no "Mark as Unread".
- The gradient is 40 pt wide at the right end of the row, from clear over 11 % at 60 % of the width to 38 % at the edge, with no animation. On the Mac it has the shape of the row highlight and stands under the text, the arrow and the ring; on the phone it is cut by the card.
- Colour is not the only sign: the word of the state stays in the second line, and VoiceOver says "unread" after the title.

**Not chosen.** A: a bold title for an unread session, and a failed one keeps its red edge after you read it. C: a dot at the right edge.

Built in `plugins/agents/rules_rowedge.go` (the rule), `toJudge` in `needsyou.go` (the mark) and `RowEdge` in `client/ClubmateShared` (the drawing). Behaviour: `docs/agents.md` § Needs you.
