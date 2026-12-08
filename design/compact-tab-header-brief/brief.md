# Compact tab bar and part header — brief

## Ask

The user, 8 Dec 2026, verbatim:

> Можешь с дизайнером поговорить, как мы можем чуть уменьшить место занимаемое табом и шапкой контейнера. Мне кажется что 2 такие жирные полоски как-то так себе, особенно у нас бывает открыт только 1 таб. Нужны идеи, креатив

Goal: ideas from Claude Design for how the Mac workspace container uses less vertical room for the tab bar and the part header.

## Today

Screenshot: `today.png` (the user's, 8 Dec 2026). Sizes from the code:

| Element | Size | Code |
|---|---|---|
| Window edge to tab bar | 8 pt | `PaneGlass.gap` |
| Tab bar (glass capsule) | 32 pt; tab chip 22 pt, front tab 26 pt; glyph tile 20 × 20; + 24 × 24 | `TabBar.height`, `TabBar.swift` |
| Gap tab bar to part | 8 pt | `WorkspaceLayout.panes` (`VStack(spacing: gap)`) |
| Part header | 32 pt + 1 pt border; padding 8 pt / 4 pt; buttons 22 × 24 | `theme.header` (12 × 8/3), `PartView.swift` `PartHeader` |
| Chrome above the first content line | 81 pt | |

Settled rules: `design/features/workspace-container/rules.md`, `design/features/tab-model/rules.md`.

## Canvas

- Canvas "Clubmate · compact tab header": https://claude.ai/artifact/HrCJxcZkGd2prZzVmXowEg
- Page `seed`: `Main.dc.html` (today's shot + sizes), `WCF-2-Components.dc.html` (cm.css blob rewritten to the canvas copy).
- Assets: `today.png` → `c858238340bd78c1c03dc93c5d77cac2`, `cm.css` (repo `design/language/source/cm.css`) → `db5fe8b21df5d44c5a8c14cd2ad49288`.

## Round 1

Prompt: `prompt-r1.md` (sent as one paragraph). Asks for 5–6 directions on page `r1`, each with 4 frames (1 tab + 1 part, 1 tab + 2 parts, 3 tabs + 2 parts, sidebar hidden), points saved against 81 pt, hover and header-drag behaviour, rules that change, and the designer's pick.

In-use key list given to the designer: `keys-in-use.txt` (from `docs/shortcuts.md`, 8 Dec 2026), plus ⌥⌘D (macOS).

Result: `round-1/README.md` (six directions A Fold, B Lens, C Float, D Shelf, E Bottom line, F Hairline; designer's pick B + C's hover name tag). Chat: https://claude.ai/chat/588a6a4e-2f08-4abd-8efa-04adea2c9914. Ruled: see § Final set.

## Final set

Ruling (the user, 8 Dec 2026): B Lens + C's name tag, with the note «не знаю даже, мне кажется что чуть идея с контекстом тогда будет странно выглядеть? представь что у нас будет 4 сессии в одном табе». Prompt: `prompt-final.md`. Six boards F-1…F-6 on canvas page `final` (~17 min), exported with `rules.md` to `design/features/compact-tab-header/`.

Ask pages (one board each, no raster images, about 0.4 MB each): `final/ask-F-1.html` … `final/ask-F-6.html`. F-1 and F-2 draw the asked 4-session tab: 2 running, 1 needs you, 1 done.
