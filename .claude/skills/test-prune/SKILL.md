---
name: test-prune
description: Use when asked which Clubmate tests are unneeded, redundant, slow or worth deleting, when a suite or package takes too long, when a test file you touch holds tests that re-prove what others prove, or when deciding whether a new test is worth adding — Go packages, internal/macui and the Swift XCTest targets.
---

# Test prune

A test earns its place when it names a failure that a user would suffer and that no cheaper test shows. Coverage, test count and "it never failed" are signals. They never prove that a test is unneeded.

The audit only reports. It deletes nothing. Deletion is a later change that the user approves, one commit whose message names the last sha that still holds the removed tests, so a test can come back when a bug gets past the suite (`git grep -n <symbol> <sha> -- '*_test.go'`).

## Tools

| Tool | What it gives |
|---|---|
| `python3 -I .claude/skills/test-prune/failures.py --root .` | Each test that failed in a Claude Code session log of this repo, and why, from what happened between the fail and the next pass in the same session. `--json` adds each case (session, time, edited files). `--since 2026-11-01` limits the runs. About 15 s for all logs. |
| `python3 -I .claude/skills/test-prune/subsumed.py ./plugins/<pkg>` | Per top-level Go test: its covered blocks, the blocks no other test covers (`unique_blocks`), its seconds, and the cheapest tests whose coverage holds all of its own (`subsumed_by`). A test that drives a plugin process through the harness has no in-process coverage: its row has `unique_blocks` null and a note. `--coverpkg ./...` counts blocks in other packages too. About 15 s for 30 tests. |
| `go test -json -count=1 ./<pkg> \| jq -r 'select(.Action=="pass" and .Test and (.Test\|contains("/")\|not)) \| "\(.Elapsed)\t\(.Test)"' \| sort -rn` | The cost of each test. |
| Backlog tasks tagged `epic/flaky`, and `research/2026-11-14-ci-flakes.md` in clubmate-notes | CI flakes. |

`failures.py` kinds:

| Kind | Between the fail and the next pass | What it says about the test |
|---|---|---|
| `caught` | only code edited, not the test | It caught a regression. Strong reason to keep. |
| `flaky` | nothing edited | It fails without a cause. Fix it, or cut it if it has no other value. |
| `stale-build` | only `make app` or a build | Not the test's fault. |
| `expected` | the test file was edited before the fail | Test-first or an unfinished change. Says nothing. |
| `test-followed` | only the test edited | The behaviour changed on purpose. A test that only does this is a cost. |
| `mixed`, `unresolved` | both, a shell edit, or no pass in that session | Read the cases with `--json` before you count them. |

## Steps, for each package

1. **Cost.** Count the tests and time them. Start with the packages that cost most.
2. **History.** Run `failures.py` once for the repo. A test with `caught` cases stays unless a cheaper test now covers the same break.
3. **Coverage.** Run `subsumed.py` for the package. A test with `unique_blocks` 0 and a `subsumed_by` list is a candidate, nothing more.
4. **Value.** Read every test of the package against the rules below, not only the coverage candidates: coverage orders the reading, it does not choose what to read. A view or wording test often has many unique blocks.
5. **Mutation.** For each candidate that guards behaviour, break the code it guards in one serious way (drop a condition, skip a call, return early), run the package, then restore the file and check `git diff` is empty. If only the candidate goes red, it is the only guard of that break: keep it when the rules say the failure matters. If a cheaper test also goes red, the candidate is redundant. Do mutations in your own worktree, never in a checkout another session uses.
6. **Report.** One table per package: test, verdict (keep, cut, merge into, speed up), reason, evidence (failure kinds, unique blocks, seconds, mutation and which tests went red). Show it with `docs_present`.

## Keep: the failure matters

- Lost or replayed work: plugin state that survives a plugin and a core restart (`CLAUDE.md` requires one such test).
- Compatibility with a phone on an App Store build (`make store-contract`, `docs/remote.md` § Compatibility with store builds) and with files or peers an older build wrote.
- A user-only check that refuses a call from an agent session, and any other crossed security boundary.
- A field that the Go plugin decides for the clients (`needsYou`, counts, grouping): the rule lives in one place and the test with it.
- Races, hangs, leaks and process ownership: a test of overlap, cancel or restart often covers no unique line, yet it is the only guard of that behaviour.
- Input, focus or a key that reaches the wrong place.
- The lint and guard tests: `tools/testlint`, `tools/colourlint`, `TestAllowListOnlyShrinks`, `TestInstructionsFitClaudeCodeCut`.
- A shipped bug with a cause that is not obvious.

## Cut: the failure does not matter or another test shows it

- Wording, labels, defaults, layout numbers, icons and empty-state looks.
- That a command calls a fake; one case for each field, flag or option where one case proves the path.
- Encode and decode by the same build.
- A feature combined with another feature when each is tested.
- An assertion at a second layer that a cheaper layer already makes (a macui or XCTest case that re-checks what a Go plugin test checks).
- A test that only ever failed as `test-followed`.
- In a view test (an SDUI tree from `mainView`, `sidebarView` and the like): labels, icons, tones, variants, button order, tooltips, the shape of a drawn flow. Keep one test per view that runs `isdui.Validate` and `shortcuttest.RequireDeclared`, and the assertions of a rule the plugin decides (grouping, counts).

Speed up: a harness test (`testutil.NewPluginHarness`) that only checks argument validation or one refusal moves to an in-process test; keep one harness journey per plugin that runs the real flow end to end.

Merge before you cut: when two tests share a slow setup, one test that walks the whole flow costs less than both.

## Swift and macui

`subsumed.py` is for Go only. For `internal/macui` use `failures.py` and `go test -json` times; each macui test starts the app, so a step that starts where another test ends joins that test. For the Swift targets use `failures.py` (XCTest lines) and the durations in the `.xcresult`, then the same rules and mutations.

## Mistakes

| Belief | Fact |
|---|---|
| "Its coverage is a subset of another test, so it is redundant." | `TestParallelTriggerRunsOverlap` (`plugins/triggers`) has 0 unique blocks, but when `fire.go` ignores `Parallel` only it fails (a hang). Do the mutation. |
| "The coverage candidates are the list." | On `plugins/triggers` the 8 lowest-coverage tests gave 3 cuts; reading all 33 gave 11 cuts, 5 trims and 5 merges or moves, mostly view and wording tests with many unique blocks. |
| "It never failed, so it is useless." | Most guards never fire. Judge the failure it names. |
| "It is the only test that catches this mutation, so keep it." | `TestNoTriggersShowGhostFlow` is the only guard of the empty-page ghost flag, but that is a look, not a failure a user suffers. The rules decide. |
| "It is flaky, so delete it." | Flakiness is a bug in the test or the product (`docs/testing.md`). Cut it only when it has no value by the rules. |
| "`grep -c -- '--- FAIL'` over the logs counts failures." | Each record and replay repeats the output. Use `failures.py`. |
