# Colour tokens look check (#1032, T7, 3 Dec 2026)

Before = `main` 572b6b78e, after = `feat/colour-tokens` 0f4bf6572. Each PNG is a pair: left before, right after, a coloured line between them (`iphone-accent-probe-after-*` shows the branch only: content and sheet).

- Mac: test-app, Mate dark and light. The branch app ran on the same core and data as the `main` app. Gallery pages are cut-down copies of `GalleryFixture.json`.
- iPhone 18 Pro and iPad Pro 11-inch (M5), iOS 27 simulators, fixtures.

| Area | Result |
|---|---|
| Mac Agents (waiting card, failed session), Backlog, Settings (General, Shortcuts, Backlog, Remote), gallery requests, gates, repos, badges | identical pixels |
| Mac Processes, gallery tables, tabs chip, guide and graph cards | same colours; only counters, timers and a pulse differ |
| Mac Graphs section | not captured (the focus command failed); graph cards are compared in `mac-gallery-guide-*` |
| Mac Inbox kind icons, unread dot, secondary text | intended change |
| Mac Settings shortcut "when" lines (`theme.muted`) | intended change |
| Phone Backlog "Done" swipe (teal) | intended change |
| Phone "Add Mac" failure and "compaction failed" (`dangerInk`) | intended change |
| Phone question option and SDUI table selection in a scroll view (`selectedRow`) | intended change |
| Phone SDUI table meter track (`chipFill`) | intended change |
| Phone accent in content and a sheet | light #357A27, dark #A6D85B |
| Phone accent swatch in a navigation bar | light #347926; dark reads lighter (#BAEC6F, #CBFD80) on the toolbar glass; branch only, `main` has no probe |
| Untinted Toggle, documents, wiki, quiz, task card | identical pixels |
| Row chevrons, SDUI table labels, unticked report circle (`.tertiary` → `faint`) | drift, #1635; fixed after the check with the `rowFaint` role: equal to `main` (also the skipped check step on Connection) |
| Accent washes and rings behind a presented sheet no longer grey out | drift, #1639; fixed after the check, the alpha roles come from the tint: equal to `main` |
| `-sdui-gallery all` crashes on both builds | older defect, #1636 |
| Board `cm.css` tone border 48 % (`board-cm-css-tone-border-AgentNodes.png`, top before) | intended change |
