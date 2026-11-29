# Codex agent brief

Design pass on starting an agent session with OpenAI Codex in the Agents section, 29 Nov 2026. Scope of v1 is "Chat + MCP" (the user's pick).

The user's words are in `prompt.md` (Russian as written, and the brief sent to the designer).

Canvas "Clubmate · codex agent": https://claude.ai/artifact/JDmo2QJwZQmbXSsGddUXo9 (pages Today: real shots; Seed: the sessions-declutter final boards Agents-1280-Mate, Drawer-640-MateLight, C-Agents, Rules; r1: round 1, rejected; r2: round 2, agent modules). Chat https://claude.ai/chat/144b3c1e-9756-40ad-aafa-a66a26ec266d. Assets: cm.css `/_blob/49e2b4a4cb9484db53259162cdb05aca`, c.css `/_blob/5c6e09b74e2204210020553abd3f09c8`, shots `today/mac-1280-agents.jpg` `/_blob/80ad215d3bf339e34726570e40048a79`, `today/mac-1280-ring-popover.jpg` `/_blob/73686981b553cd1f258d0f97e1a1d759`, `today/mac-640-light-drawer.jpg` `/_blob/3baef0095102ce1055487564cb6b16ec`, `today/phone-agents-dark.jpg` `/_blob/567f43bb655e841e57d2cbca36848374`.

- `prompt.md`: the brief as sent.
- `today/`: the shots on page Today, from the sessions-declutter visual check (`design/features/sessions-declutter/check/`, test app, 28 Nov). No shot of the open composer chip menu: the Seed Rules board § 5 describes it.
- `round-1.json`, `round-1.html`, `boards/r1-rejected/`: round 1, two agents. The user rejected it ("оно все не так"): agents must be modules for N ACP agents.
- `prompt-r2.md`: the round 2 brief, after the backend spec `clubmate-notes/superpowers/specs/2026-11-29-codex-sessions-design.md`.
- `round-2.json`, `round-2.html`, `boards/r2/`: round 2, agent modules (what the user picks from). Build: `node scripts/design/boards-page/build.mjs design/codex-agent-brief/boards/r2 design/language/html/assets design/codex-agent-brief/round-2.json design/codex-agent-brief/round-2.html`.
- `prompt-r3.md`, `today-r3/` (real test-app shots of cron, trigger, backlog Start, graphs, 29 Nov), `boards/r3a/` (round 3 before the Q0 addition), `boards/r3/`, `round-3.json`, `round-3.html`: round 3, where model, effort and mode live and agent/model/effort where sessions start.
- `prompt-r4.md`, `today-r4/` (the user's own shot, 29 Nov), `boards/r4/`, `round-4.json`, `round-4.html`: round 4, the model in the sessions list.
- `final.json`: the final page config for `design/features/codex-agent/boards.html`.
- The ruling and the boards are in `design/features/codex-agent/`.
