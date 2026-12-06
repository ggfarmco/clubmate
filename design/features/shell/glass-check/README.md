# Glass check (backlog #1697)

Shots of the test app (`MACUI_LOOK=<dir> make mac-ui-test`, light is the system look, `MACUI_DARK=1` is Mate dark). `ui snapshot` draws the window without the desktop behind it, so the glass ground shows as the plain 80 % tint colour; the blur over the desktop is not in these shots.

| File | What |
|---|---|
| 1-main-split-session-1280-dark | main pane + a second session in the split |
| 2-main-nvim-split-1280-dark | main pane + nvim in the split |
| 3-scratch-cmd-j-1280-dark, 6-…-light | ⌘J scratch screen |
| 4a-narrow-800-scratch-drawer-dark | 800 pt, scratch screen, drawer over the nvim surface |
| 4b-narrow-800-drawer-dark, 7-…-light | 800 pt, main screen, drawer |
| 5-main-split-session-1280-light | Mate light, main + split |
| 8-main-terminal-split-1280-dark | main pane + terminal in the split |
| 9-welcome-light, 10-welcome-dark | start window (no workspace): one card on the glass, a 32 pt header with the bell, lights centred on it |
