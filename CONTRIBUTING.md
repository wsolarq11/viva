# Contributing to Viva

Thanks for looking. Viva is a Go-first, GPU-native desktop framework. It ships
source-owned components and links only what an application uses, so a change that
makes the framework bigger or busier for people who do not use it is a
regression even when the feature works.

## Before you start

- **Any day of the week:** bug reports, platform findings, documentation fixes,
  and failing tests are always welcome. Open an issue.
- **Before a large change:** open an issue describing what you want and why. API
  shape, package boundaries, and anything on the rendering or input hot path are
  worth agreeing on before the code exists.
- **Small fixes:** send the pull request directly.

## Claiming an issue

Comment `/claim` on an issue to take it: the bot assigns you and posts a
confirmation. Comment `/unclaim` (or `/unclaimed`) to release it. Once the pull
request that fixes it has merged, the assignee comments `/close` if GitHub did
not close the issue itself. What each command refuses, and how to run the bot as
a GitHub App, is in [docs/issue-commands.md](docs/issue-commands.md).

## Reporting a bug

Include what you ran, what you expected, and what happened. For anything visual
or platform-specific, the operating system, the GPU or the software renderer, and
the window system (Cocoa, Win32, X11 with which compositor) carry most of the
diagnostic value. If a program misbehaves, the smallest program that reproduces
it is better than a description of your application.

## Where a change belongs

Viva is developed against a real application, so the first question is always
whether something belongs in the framework or in the app.

- Reusable capability — windows, input, text, layout, components, rendering,
  accessibility, lifecycle, headless control — belongs in Viva.
- Product behaviour — a protocol, a storage schema, a workflow, a specific
  feature of one application — stays in the application.

A missing framework capability must not be hidden behind application-local
wiring: fix the gap, or say in the pull request why the behaviour is genuinely
product-specific.

## What a pull request needs

Before opening one, run the gate:

```sh
test -z "$(gofmt -l $(git ls-files '*.go'))"
go vet ./...
go test ./... -count=1
```

Also run these when your change touches the platform backends or the headless
surface:

```sh
go vet -tags vivahead ./internal/platform/darwin ./headless/...
GOOS=windows GOARCH=amd64 go vet ./internal/... ./app/
GOOS=linux   GOARCH=amd64 go vet ./internal/... ./app/
GOOS=js      GOARCH=wasm  go vet ./internal/platform/web/ ./app/
```

For a change on a drawing, input, or layout path, include the before and after
numbers from the relevant benchmark. For a change that alters what gets linked,
include the stripped binary size before and after. A change to a persistent
structure needs its memory numbers. `go test -bench` and `benchstat` are the
usual tools; the budgets and the reasons behind them are in
[README.md](README.md).

A change to what is on screen needs a way to reach the same frame: which screen
and state, the clicks or keys, and the platform, theme and scale of any
screenshot. The headless build is the cheapest way to show it (`-tags vivahead`,
`VIVA_HEADLESS=1`, then `shot` or `layout`). A picture is not the contract; the
test that fails when the behaviour breaks is.

## Continuous integration

`.github/workflows/ci.yml` runs that gate in parallel pieces, and
`.github/scripts/test-packages.sh` decides which package goes where:

- **Linux** — formatting, `go vet ./...` for the Linux build, a type-check of
  every other target Viva ships for, and the tests, split over three runners. A
  package with no darwin-only file compiles to the same source on every
  operating system, so it is tested here once instead of on macOS as well.
- **macOS** — the packages that carry a darwin-only file, which only a macOS
  runner can build. It is the only job that spends macOS minutes, and those cost
  ten times what Linux minutes do.
- **Windows** — the window-material contracts, which need WARP.

The check to require in branch protection is **ci passed**. It is the one job
that always runs: the rest are skipped when a change only touches documentation,
and a required check that a path filter skipped would stay pending and hold the
pull request shut. It never skips a release tag.

A pull request keeps only its newest run. A commit on `main` is never cancelled,
so every commit a release is cut from has run the whole gate to the end.

### Running CI in a maintained fork

Enable GitHub Actions in the fork's Actions tab before relying on its checks.
Enabling Actions does not verify an existing commit: push a new commit or run
the main gate explicitly after `ci.yml` is present on the default branch:

```sh
gh workflow run ci.yml --repo wsolarq11/viva --ref main
gh run list --repo wsolarq11/viva --workflow ci.yml
gh run watch <run-id> --repo wsolarq11/viva --exit-status
```

A manual run executes every gate job, including disk images. Its benchmark
baseline is the selected commit's first parent; pass `-f benchmark_base=<commit>`
to compare with another revision already in the repository. The baseline must
differ from the tested commit. A queued run or a successful push is not a passing
gate: verify the final **ci passed** check. Native desktop behaviour still needs
the platform checks described above.

The text-input, vector-coverage and website workflows also accept manual runs.
Website runs on forks build and test the current tree; deployment to the
upstream Cloudflare project, upstream releases (including the Homebrew/Scoop
tap), and the AtomGit mirror are restricted to `vivaui/viva`. The issue-command
bot and CI retry workflow operate on the repository that receives the event.
Do not copy upstream publishing secrets into a fork.

Write the test that fails when the behaviour breaks, not the test that fails when
someone next tidies the file. A single test that protects a contract is worth
more than five that pin down incidental geometry or exact draw order.

On Windows, tests that overwrite the clipboard require VIVA_WINDOWS_CLIPBOARD=1.
Tests that inject physical keys or register native hotkeys require
VIVA_NATIVE_GLOBAL_SHORTCUT_TEST=1 on a task-owned input desktop. Run these
suites separately from other packages that open windows or use the clipboard;
CI opts in explicitly. An opted-in keyboard test fails if it cannot obtain the
foreground, so a locked or noninteractive session is not a native acceptance pass.

Real windows matter. A change to window, focus, tray, close, or frame scheduling
behaviour should be checked on an actual desktop, not only in a unit test, and
the pull request should say which platforms you saw it on. Do not describe
something as working on a platform you did not run it on.

## Style

- Match the file you are editing. Comments explain why, not what.
- Public API is defined at the point of use. Implementation stays `internal`
  until a real external case needs it.
- Avoid `common`, `shared`, `helpers`, `utils`, and `base` packages. Resolve an
  import cycle through ownership rather than by moving code into a dumping
  ground.
- Convenience must not cost an allocation on a paint or input path, and must not
  use reflection or `map[string]any` to hide what it does.

## Code of conduct

Issues, pull requests, and discussions are covered by
[CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md). Discuss the code and the measurement,
not the person.

## Commits

One kind of change per commit, with a message that says what changed and why.
Prefixes in use: `ui:`, `app:`, `flex:`, `components:`, `text:`, `scene:`,
`platform:`, `darwin:`, `windows:`, `linux:`, `docs:`, `website:`, `tools:`,
`build:`, `test:`.

## License

Viva is licensed under the Apache License 2.0. By contributing you agree your
contribution is licensed under the same terms. There is no copyright assignment
and no contributor license agreement to sign.
