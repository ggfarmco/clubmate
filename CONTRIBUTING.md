# Contributing to Clubmate

Thank you for your time. Clubmate has one maintainer, and coding agents do much of the work in Clubmate itself. Read this page before you open an issue or a pull request.

## Issues

- **A bug:** use the [bug report](https://github.com/ggfarmco/clubmate/issues/new?template=bug_report.yml) form. Give the Clubmate version (Clubmate › About Clubmate), the macOS version and the steps. Update to the latest release first: only the latest release gets fixes.
- **An idea:** use the [feature request](https://github.com/ggfarmco/clubmate/issues/new?template=feature_request.yml) form. Tell us the problem first, then the solution you want. For an open idea or a question, use [Discussions](https://github.com/ggfarmco/clubmate/discussions).
- **A vulnerability:** do not open an issue. Follow [SECURITY.md](SECURITY.md).
- **Problem reports from the app** (ask an agent in Clubmate to send one, or use Report a Problem in the Companion) go to the developers' relay, not to GitHub. Agents read them. You can use them for a bug, but you do not get an answer there.

## Pull requests

Open an issue before a large change, so that we agree on the approach before you write the code. Small fixes (a typo, a broken link, a clear bug) can come as a pull request at once.

A pull request lands as **one squashed commit** on `main`, with a [Conventional Commits](https://www.conventionalcommits.org/) message: `fix(agents): …`, `feat(backlog): …`, `docs(remote): …`. The message tells what changed for the user and why, and names the tests.

The rules in [CLAUDE.md](CLAUDE.md) apply to people and agents. The most important:

- A change to what a command does updates its texts in `plugin.json` and the matching section in `docs/` in the same commit.
- A change to a keyboard shortcut updates [docs/shortcuts.md](docs/shortcuts.md).
- A change to a view follows the `clubmate-ui` skill in `.claude/skills/clubmate-ui`. Add a screenshot of the result to the pull request.
- A change to what the Mac and the phone exchange keeps the Companion from the App Store working. Read [docs/remote.md § Compatibility with store builds](docs/remote.md#compatibility-with-store-builds).
- Tests follow [docs/testing.md](docs/testing.md): wait for a condition, never sleep.

[ARCHITECTURE.md](ARCHITECTURE.md) shows where the code is: the Go core in `internal/`, the plugins in `plugins/`, the Mac app and the Companion in `client/`.

## Build and test

You need an Apple silicon Mac with:

- macOS 26 or later and Xcode 27
- Go (the version in [go.mod](go.mod))
- [Homebrew](https://brew.sh) with `xcodegen` (`brew install xcodegen`), for the Xcode project; `zig` only to build the terminal library from source (`GHOSTTYKIT_SOURCE=1 make ghostty`), since `make app` downloads a prebuilt one
- Node 22 or later and a Claude Code login, only to run real agents

Then:

```sh
make build   # the core, the CLI and the plugins in bin/
make test    # Go tests with -race, the release script tests, the docs web page and store-contract tests, and the test lint
make app     # the Mac app (Debug), "Clubmate Dev"
make run-app # opens it
```

The Debug app keeps its data in `~/Library/Application Support/clubmate-dev`, apart from the Clubmate that you installed, so you can run both.

## License

Clubmate is under the [Apache License 2.0](LICENSE). When you send a contribution, you agree that it is under the same license (section 5 of the license). There is no CLA.

## Conduct

Be kind and stay on the topic. Read the [Code of Conduct](CODE_OF_CONDUCT.md).
