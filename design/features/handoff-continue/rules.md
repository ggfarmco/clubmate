# Handoff continue — rules (Claude Design round 1, 3 Dec 2026)

The problem: after an automatic handoff the old session is closed. On the iPhone and the iPad it was a dead end; on the Mac the way on was a quiet footer.

Canvas "Clubmate · handoff continue": https://claude.ai/artifact/PPHh73PUAr15n7bCBTs92V (pages Today, Seed, Round 1). Chat: https://claude.ai/chat/6c1c4fad-d3fa-4e51-aba3-651ebd3e5e95. Brief, real shots and the round page: `design/handoff-continue-brief/`. No product code exists yet.

**Fixed before the round (the user).** Only a button: no auto-follow to the new session on any client, no toast. Mac, iPhone and iPad behave the same.

**Ruling (the user, 3 Dec 2026).** Direction **A with the state** (the designer's pick). Not chosen: A with a fixed caption, B (a button under the notice), C (the notice is the link).

Boards (a PNG next to each `.dc.html`; all on one page in `boards.html`, built from `boards.json`):

| Board | Shows |
|---|---|
| `R1-A-Mac-1280` | Mate dark: the footer with caption and primary button |
| `R1-A-Mac-640` | Mate light: running, renamed new session, new session closed, new session deleted |
| `R1-A-iPhone` | Dark: the "closed" capsule becomes the button |
| `R1-A-iPhone-states` | Chain, closed, deleted, Mac offline, long title, largest text size |
| `R1-A-iPad` | 11" dark: the closed session, and the new session with the way back |
| `R1-A-Way-back` | "Earlier session": Mac header, iPhone ••• |
| `rounds/` | The round as the designer drew it, with B and C |

The final boards are the round's boards with columns B and C cut out, two changes: the "Earlier session" icon is today's `clock.arrow.circlepath` (the designer drew `arrow.turn.up.left`, which the app uses for "from ‹parent›"), and inline code is readable in dark.

## Footer of a handed-off session

1. **Caption** (muted): `Continued in a new session · ‹state›`. The state is the new session's state word and follows it live. The handoff reason is not repeated: the notice above has it.
2. **Button:** `Open new session`, icon `arrow.turn.down.right`, primary. Key ⌘⏎ (Mac, and iPad with a hardware keyboard; listed in the ⌘-hold overlay).
3. **Mac:** one row, caption left, button at the right edge, at 1280 and 640. The caption gives way and wraps; the button never does.
4. **iPhone and iPad:** caption centred above the mic and the button. The button takes the place of the "This session is closed" capsule; the mic stays. Caption two lines at most. At the largest text sizes the button is full width, the mic drops below it, the label is never cut.
5. **Press:** the new session opens in place and is selected in the sidebar (Mac, iPad). On the iPhone ‹ Back still goes to the list. The old session stays in Closed.

## States

| State | Caption | Button |
|---|---|---|
| New session open | `Continued in a new session · Running` (or its state word) | primary |
| Its title differs from this one | `Continued in “‹title›” · ‹state›`, the title cut at 48 characters with "…", the state always shows | primary |
| Handed off again (chain) | `Continued after 2 handoffs · ‹state›` | opens the last session of the chain |
| New session closed | `Continued in a new session · Closed` | same label and key, plain style |
| New session deleted | `The new session was deleted.` | none, no key; no Reopen. iPhone and iPad show today's "This session is closed" capsule under it |
| Mac offline (phone only) | `Continued in a new session · Mac offline` | live; opens as any session opens while the Mac is offline |

## The way back

- The notices ("Handed off to a new session", "Continues a session handed off by itself") stay text on every client.
- Mac: the header button "Earlier session" stays as today.
- iPhone and iPad: "Earlier session" (`clock.arrow.circlepath`) is the first item of •••, only when `handoffFrom` is set. It opens the closed session in place. In a chain it steps back one session at a time.
- **Chain list (the user, 5 Dec 2026).** When the chain has 3 sessions or more, the button is "Handoff chain" and shows the whole chain as a list instead of stepping back one session: on the Mac a popover under the header button, on the iPhone and the iPad a submenu of •••. Rows `‹n›. ‹title›` with `‹state› · ‹start time›`; this session reads "This session" and is not pickable. The plugin sends the chain as `handoffChain` in `agents.sessions` (`docs/agents.md` § What agents can do, Handoffs).

## For the builder

- No new SDUI node or prop: `sdui.HStack(sdui.MutedText(caption), sdui.Spacer(), button)` with `sdui.WithShortcut(…, "cmd+return")` and `sdui.VariantPrimary`. Footer: `plugins/agents/view.go` (`transcript` footer, `rec.closed() && rec.HandoffTo != ""`, about line 192); press: `actOpenHandoff` in `plugins/agents/actions.go`, which must take the chain's last session.
- Caption, target and button style are decided once in the plugin and sent in `agents.sessions` as a new field (CLAUDE.md: shared meaning is a plugin field; the Mac and the phone only draw it). Add only; a store-build phone ignores it (`docs/remote.md` § Compatibility with store builds, `make store-contract`).
- Phone: `client/Companion/Plugins/Agents/SessionDetailView.swift` (`ComposerView` closed state, `closedLabel` / `reopenButton`; the ••• menu), `client/ClubmateProtocol/Sources/ClubmateProtocol/AgentSession.swift` (the new field; `handoffTo` / `handoffFrom` exist), fixtures in `client/Companion/App/FixtureTransport.swift`, an XCUITest in `client/CompanionUITests` (closed handed-off session → tap → new session).
- Docs in the same commit: `docs/shortcuts.md` (plugin shortcuts table and Companion on iPad), `docs/agents.md` (the Handoffs bullets under § What agents can do).

## Not drawn (calls for the builder)

- New phone with a Mac that sends no new field: if `handoffTo` names a listed session, caption `Continued in a new session` and the button; else today's capsule.
- A chain whose last session was renamed: use the chain caption.
- The state word is the one the new session's header shows; with none, drop `· ‹state›`.
- Check ⌘⏎ in the Code section's chat panel, where "Send review" has the same key.
