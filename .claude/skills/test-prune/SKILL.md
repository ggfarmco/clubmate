---
name: test-prune
description: Use when asked which Clubmate tests are unneeded, redundant, slow or worth deleting, when a suite or package takes too long, when a test file you touch holds tests that re-prove what others prove, or when deciding whether a new test is worth adding — Go packages, internal/macui and the Swift XCTest targets.
---

# Test prune

The rule is in `docs/testing.md` § Which tests stay (the user, 22 Dec 2026): tests are scaffolding, deleted before the landing, and a test stays only when it pins a behaviour that a user would miss or caught a real break. That section wins over a line below that keeps more.

The default for a test with no catch and no Keep rule is: delete. The deletion is one commit whose message names the last sha that still holds the removed tests, so a test can come back when a bug gets past the suite (`git grep -n <symbol> <sha> -- '*_test.go'`).

The whole-repo audit of 11 Dec 2026 is in clubmate-notes `research/test-prune/` (one report per part, `triggers.md` is a short model). Read the part you touch before you audit it again. The cleanup of 11 Dec removed the tests its strict recount (`<part>-strict.tsv`) marked cut; `1b0ce725d` is the last commit that holds them.

## Tools

| Tool | What it gives |
|---|---|
| `python3 -I .claude/skills/test-prune/failures.py --root .` | Each test that failed in a Claude Code session log of this repo, and why, from what happened between the fail and the next pass in the same session; `median_s` is its median pass time in the logs. `--json` adds each case (session, time, edited files). `--times` lists the median pass time of every test seen in the logs: the only cost source for macui and the Swift UI tests when you may not run them. `--since 2026-11-01` limits the runs. Works from a worktree. About 15 s. |
| `python3 -I .claude/skills/test-prune/subsumed.py ./plugins/<pkg>` | Per top-level Go test: covered blocks, blocks no other test covers (`unique_blocks`), `seconds` in one package run (`alone_s`: run alone, which pays the plugin build each time), and the cheapest tests whose coverage holds all of its own (`subsumed_by`). `--coverpkg ./...` counts blocks in other packages too; use it for base packages (`paths`, `rpc`) and when the logic lives in a shared package (`plugins/internal/automation`). |
| `go test -json -count=1 ./<pkg>` | Cost per test. Read `-v` output when a test seems missing. |
| Backlog tasks tagged `epic/flaky`, and `research/2026-11-14-ci-flakes.md` in clubmate-notes | CI flakes. |
| `git log -S 'func TestX(' --format='%h %s'` | The commit that added a test: a `fix:` commit names the bug it guards. |

`failures.py` kinds:

| Kind | Between the fail and the next pass | What it says about the test |
|---|---|---|
| `caught` | only code edited, not the test | It caught a regression. Strong reason to keep. |
| `flaky` | nothing edited | It failed without a visible cause. A harness test under load, a regenerated golden or an input changed in another worktree also look like this: read the cases with `--json` before you count it. |
| `stale-build` | only `make app` or a build | Not the test's fault. |
| `mass` | more than 10 tests failed in the same run | A build or setup break. Says nothing about the test. |
| `expected` | the test file was edited before the fail | Test-first or an unfinished change. Says nothing. |
| `test-followed` | only the test edited | The behaviour changed on purpose. |
| `mixed`, `unresolved` | both, a shell edit, or no pass in that session | Weak. Read the cases before you use them. |

## Steps, for each package

1. **Cost.** Count the tests and time them in one package run. Start with the packages that cost most. A package with more than about 150 tests is split by files between readers; one session does all the mutations.
2. **History.** Run `failures.py` once for the repo. A test with `caught` cases stays unless a cheaper test now covers the same break.
3. **Coverage.** Run `subsumed.py` for the package. A test with `unique_blocks` 0 and a `subsumed_by` list is a candidate, nothing more. A harness test has no in-process coverage (`unique_blocks` null). A harness test is any test that ends in `testutil.NewHarness` or `NewPluginHarness`, also through a `start*` helper, or that runs a binary from `testutil.BuildBinary`. In a package where most tests are harness tests, coverage gives nothing: read and mutate.
4. **Value.** Read every test of the package against the rules below, not only the coverage candidates: coverage orders the reading, it does not choose what to read. A view or wording test often has many unique blocks. Check that the name says what the test asserts.
5. **Mutation.** Every cut or merge for redundancy needs one: a reader's "a cheaper test covers it" was wrong in about one claim of five. Break the code the candidate guards in one serious way (drop a condition, skip a call, return early), then:
   - Make sure it builds (`go vet ./<pkg>`): a mutation that leaves a name unused does not compile, and `go test -json` then shows no test, which reads like "nothing went red". Keep each name used (`_ = held`).
   - Check that the line is on the candidate's path (a `panic("here")` on it turns the candidate red).
   - Run the candidate and the tests that claim to cover it, alone, with `-run '^(TestA|TestB)$' -timeout 60s`. A hang counts as red and names its test only when the run is small.
   - Restore the file at once and check that `git diff` is empty. Mutate only in your own worktree.

   | Result | Meaning |
   |---|---|
   | only the candidate goes red | It is the only guard of that break: keep it when the rules say the failure matters. A merge keeps its asserts. |
   | a cheaper kept test also goes red | The candidate is redundant for this break. Check that the cheaper test is kept in its own report. |
   | nothing goes red | The candidate does not guard that code, or the code is dead or redundant. Find out which, and report a gap or dead code: a gap with a user-visible failure goes to the backlog. |

6. **Report.** One table per package: test, verdict, reason, evidence (failure kinds, unique blocks, seconds, mutation and which tests went red). Verdicts: keep, keep and fix the flake, keep and speed up, cut, trim (say what goes), merge → <test>, move in-process (name the package it goes to). The totals line counts each verdict. Show the report with `docs_present`.

A move adds a test: the old test goes only after the new one turns red on the same mutation. A cut that leaves the only `isdui.Validate` or `shortcuttest.RequireDeclared` call of a view moves that call to a kept test first.

## Keep: the failure matters

- Lost or replayed work: plugin state that survives a plugin and a core restart (one test for each piece of state, not one for each command). This wins over a `test-followed` history.
- Compatibility with peers that ship apart: a phone on an App Store build (`make store-contract`, `docs/remote.md` § Compatibility with store builds), the relay, a session host that outlives an app update, files an older build wrote. A decode test counts only when Go writes or checks its fixture, or the fixture is a stored older shape. Event-stream frames to the phone stay until fixtures cover them.
- A user-only check that refuses a call from an agent session, and any other crossed security boundary. A refusal that depends on the caller route (cm, a plugin relay, `via: remote`) stays in the harness, because only the core sets the caller.
- A security table where each row is a different bypass (URL guards, parsers of agent or network input, archive checks, abuse limits and slow readers on a public endpoint): keep every row.
- A field that the Go plugin decides for the clients (`needsYou`, counts, grouping): the rule lives in one place and the test with it. Where a client still re-derives such a rule, its client test stays until the product sends the field: file that fix, and cut the test with it.
- Races, hangs, leaks and process ownership: a test of overlap, cancel or restart often covers no unique line, yet it is the only guard of that behaviour.
- Input, focus, selection or a key that reaches the wrong place, also when only an SDUI prop carries it (`selected`, `anchor`, focus).
- A default that changes behaviour or costs money (the working folder of a new session, a review that is off by default), not one that only changes a look.
- Text that agents act on (gate findings, policy blocks, the handoff brief): keep that it reaches the session and `Contains` of the fact that matters; cut exact sentences.
- The lint and guard tests: `tools/testlint`, `tools/colourlint`, `TestAllowListOnlyShrinks`, `TestInstructionsFitClaudeCodeCut`.
- A shipped bug with a cause that is not obvious.

## Cut: the failure does not matter or another test shows it

- Wording, labels, icons, tones, layout numbers and empty-state looks; also log lines, admin stats and advice text that nobody acts on.
- In a view test (an SDUI tree from `mainView`, `sidebarView` and the like): button order, variants, tooltips, the shape of a drawn flow. Keep one test per view with `isdui.Validate` and `shortcuttest.RequireDeclared`, and the assertions of a rule the plugin decides. A golden tree (`TestLegacySlotsEqualThePreScreenTrees`, StoreContract) already holds every label.
- That a command calls a fake; one case for each field, flag or option where one case proves the path; one catalog row per node enum where one row per check function proves the check.
- Encode and decode by the same build, unless a peer on another version reads the bytes.
- A feature combined with another feature when each is tested.
- An assertion at a second layer that a cheaper layer already makes: a macui or XCUITest case that re-checks a Go plugin test or a ClubmateKit or CompanionKit test, a CLI or MCP test that re-checks an rpc refusal. Before you cut, check that the cheaper layer really has the test; if not, the verdict is "move in-process".
- A test of a view or command that only test mode has (`testapp.twoSurfaces`, `ui present approval-paths`).
- A test whose whole history is `test-followed` over several cases, when no keep rule applies.

`in.look(...)` in macui does nothing unless `MACUI_LOOK` is set: it is no assertion. `TestHelper*` functions and `TestMain` are not tests: leave them out of the counts. Benchmarks cost nothing in CI: cut only those of removed features.

## Speed up and merge

- In a harness-heavy package, merges save more than cuts. One harness journey per area (create, remove, land …) with many asserts replaces several tests that share a slow setup. Do not mix restart steps and plain steps without a reason. In macui, tests with the same start (same seed, same first steps) join; `agent tell` gives a fresh card when the first test uses it up.
- A harness test that only checks argument validation, one refusal that does not depend on the caller route, or a library through a plugin (search → `fileindex`) moves in-process, into the package where the logic lives.
- A table test whose rows each start a harness moves in-process and keeps one harness row.
- A test that waits out a product constant (a timeout in whole seconds, `persistEvery`, a frame interval, the notify rate limit) gets a seam: a package var or a Config field the test sets. An analyzer test runs one `analysistest.Run` for all its patterns.

## Swift and macui

- `subsumed.py` is for Go only. Cost: `failures.py --times`, `swift test` output for the SwiftPM packages, and `xcrun xcresulttool get test-results tests --path <nightly xcresult>` for the iPhone UI run.
- About 60 ClubmateKit tests start a real core: keep one TestCore journey per store and run the rest on a fake client.
- XCUITest: a look goes to the design check, not to a UI test. A UI test that repeats a CompanionKit unit test is cut unless it checks what only the real app shows (scroll position, focus, a stack across a relaunch). A test that every runner skips (iPad) is a gap to report, not a cost.
- The sleep rules of `docs/testing.md` and `make lint-tests` cover Go only; report fixed sleeps in Swift tests and single reads after an action in macui.

## Mistakes

| Belief | Fact |
|---|---|
| "Its coverage is a subset of another test, so it is redundant." | `TestParallelTriggerRunsOverlap` (`plugins/triggers`) has 0 unique blocks, but when `fire.go` ignores `Parallel` only it fails (a hang). Do the mutation. |
| "The coverage candidates are the list." | On `plugins/triggers` the 8 lowest-coverage tests gave 3 cuts; reading all 33 gave 11 cuts, 5 trims and 5 merges or moves. |
| "No test went red, so the candidate is redundant." | The mutation may not build, may be off the path, or the code may be dead. Check the build and the path first. |
| "The other file keeps a copy of this test." | Readers of two files each cut "because the other keeps it". Check that the cover is kept. |
| "It failed often, so it is useful." | On 22 Dec 2026, 1,249 tests had failed at least once in a month of logs and 52 of them had caught a real break. The rest were load, test-first work, mutation checks, broken manifests and intended changes. `failures.py` sees only Bash runs with an `Edit` between them: it misses `git_test`, saved outputs and edits by a script, so read the episode before you count it. |
| "It is the only test that catches this mutation, so keep it." | `TestNoTriggersShowGhostFlow` (cut 11 Dec) was the only guard of the empty-page ghost flag, but that is a look, not a failure a user suffers. The rules decide. |
| "It is flaky, so run it again until it passes." | The user ruled on 21 Dec 2026: a test that passes and fails on the same code is deleted, not rerun (`docs/git.md` § git.test). Read the failure first: when the product is at fault, fix the product and keep the test. The commit names the last sha that holds a deleted test, and what stays unguarded goes to the backlog. |
| "`alone_s` is what the cut saves." | A test run alone pays the plugin build; in the package run it costs 3–10× less. Use `seconds`. |
| "`grep -c -- '--- FAIL'` over the logs counts failures." | Each record and replay repeats the output. Use `failures.py`. |
