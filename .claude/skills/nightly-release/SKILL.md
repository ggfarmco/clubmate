---
name: nightly-release
description: Use when asked to cut a release of the Mac app by hand or from an agent session — pushes main, then a detached script tests, builds, signs, notarizes and publishes the next patch version on this Mac. The nightly release no longer uses this skill; it is the Push main and Ship steps of the Clubmate repo's `nightly` graph and runs on GitHub.
---

# Release by hand

A release the user asks for is made on this Mac by `scripts/release/ship-local.sh`: no GitHub runner and no CI run. The nightly release is separate: the last steps of the `nightly` graph (`.clubmate/graphs/nightly.json`, [docs](../../../docs/agent-graphs.md#nightly)) run `scripts/graph/ship-next.sh`, which releases through GitHub after a full CI run.

Nobody may be watching. First call `agents_afk on=true` for yourself. Never ask the user; what needs them goes to the backlog tagged `needs-you` and `release`, plus a `notify_post` of kind `stuck`.

1. In the main checkout: `git push origin main` (rejected, not a fast-forward → never force; file it and stop). The release is always the tip of `origin/main`.
2. Ship detached, so it outlives this session:
   `python3 -c 'import os,sys; os.setsid(); os.execv("/bin/bash", ["bash"] + sys.argv[1:])' scripts/release/ship-local.sh $CLUBMATE_WORKSPACE_ID >>~/Library/Logs/clubmate-ship.log 2>&1 </dev/null &`
   It picks the next patch version, says "nothing new to release" when the commit already has a `v*` tag, and works in a fresh clone, so landings into the main checkout do not change the build. It runs the build, the Go tests, the Swift tests, the lints and script tests, and the release notes at the same time, and publishes only when all of them pass. It keeps the Mac awake while it runs, and new heavy commands of agents (tests, simulator boots, `git_test`) wait until it ends. It notifies `done` or `stuck`; a stuck release published nothing and left no tag unless the message says otherwise.
3. Reply in one line: version, sha, log path. Don't install the update on this Mac (it restarts the core and kills running agent sessions); Sparkle offers it when the user is back.

When a job fails, its log is in `~/Library/Logs/clubmate-release/<version>/<job>.log` (`app`, `go`, `swift`, `checks`, `notes`). Fix the cause, land it, push main and run the script again: it takes the same version, since nothing was tagged. Never publish by skipping a job.

`ship-local.sh --dry-run <workspace> [<sha>]` does everything except the tag and the release, also for a commit that is not on main yet.

**Beta.** `ship-local.sh --beta [--dry-run] <workspace> <sha>` publishes a GitHub pre-release of a commit that is not on main, only when the user asks for one. Do not push main for it. First write `scripts/release/beta-notes.md` for this beta (what does not work, the release to go back to and how) and commit it on the branch. Run the dry run, open the DMG it keeps, then run it without `--dry-run`. Rules and numbers: [ARCHITECTURE.md](../../../ARCHITECTURE.md), Release.

**Keychain.** The script needs three things in the login Keychain: the Developer ID Application certificate, the notarytool profile `clubmate-release` (made once with `xcrun notarytool store-credentials clubmate-release --key … --key-id … --issuer …`) and the Sparkle key of account `clubmate`. When one is missing it stops and says which; use the GitHub route then.

**GitHub route** (this Mac cannot build, or the user asks for a CI build): `scripts/release/ship.sh <version> <sha> $CLUBMATE_WORKSPACE_ID`, detached the same way, version without the `v`. It pushes the tag, starts a `ci` run and `release.yml` on it, and `release.yml` publishes after the `ci` run passed; a red run deletes the tag. Details: [docs](../../../docs/agent-graphs.md#nightly).
