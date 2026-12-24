# Chat width: rules (24 Dec 2026)

Ruling: the user picked **A, one centred sheet**, and the status mark of a tool line on the left, after the chevron. B and C are in `rounds/`. Built on the Mac: `docs/agents.md` § Reading column. The boards `A-*` draw the mark on the right; the ruling wins.

Not built from the boards: the fold of a long message after 6 rows (the app keeps its own limit), the "…" on a cut code line, and the code language at the bottom of the block. The iPad follows later.

The numbers are for the 12 pt font and grow with it.

`P` = pane width, inset 16, 12 px font (577 = 80 characters). Widths depend only on `P`. No new colours or tokens. On the iPad the numbers scale with the font.

| Block | A Sheet | B Margin | C Log |
|---|---|---|---|
| Frame | `W = min(P − 32, max(888, min(0.6 P, 1320)))`, centred | content `min(P − 32, 1288)`, centred; from `P` 880: margin 240 + gap 24 + work column; below 880 one column | bands from pane edge to pane edge, text at 16 |
| Prose | max 577, left edge of the sheet | max 577, left edge of the work column | max 577, at 16 |
| User's message | bubble max `min(577, W − 48)`, right edge of the sheet | 240 in the margin beside its answer; below 880 full column above the answer | full-width band `s3`, weight 600, text max 577 |
| Long message | over 6 rows: 5 rows + Show all | over 12 rows: 11 + Show all (below 880 as A); opens in place to the content width | as A; opened text is weight 400 |
| Folded tool line | `W`, cut with "…", status at the right edge | work column, same | 16 to `P − 16`, status in a fixed 12 slot after the chevron |
| Opened tool line | same row, output box `W` | output box, work column | same row, output band `s1` |
| Code, diffs | `W`, scroll inside, "…" where a line continues | work column, same | band `s1`, same |
| Tables | `W`, equal columns, min 96, else scroll | work column, same | lines edge to edge, equal columns 96 to 288, the last takes the rest |
| Cards | `W` | work column | band, text at 16, amber lines above and below |
| Composer | `W` | full content width | last band `s2`, no box |
| Sidebar hidden, window 1600 | centred, `W` 950, side margins 317 | centred, inset 148 | text stays at 16 |
| `P` 392 | 360 | 360, one column | band 392 |
| Aside at window 1600, `P` 920 | 888 | 240 + 24 + 624 | band 920 |
| Window 2560, `P` 2280 | 1320 | 240 + 24 + 1024 | band 2280 |
| Code characters in a diff line, `P` 1320 / 392 | 114 / 41 | 133 / 41 | 173 / 45 |

The designer's pick: A, since the bubble ends on an edge that the other blocks also draw.
