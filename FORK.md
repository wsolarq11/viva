# Fork maintenance

This repository is an independently maintained fork of
[vivaui/viva](https://github.com/vivaui/viva), used by cdust. The fork's changes
and releases are maintained by wsolarq11; they do not imply upstream review or
approval. Upstream copyright, license, and attribution are retained. See
[LICENSE](LICENSE).

## Changes carried by this fork

The initial fork is based on upstream commit
`6db0e0fe750d7e4006015565744eee84a626dc0b`, including its Windows 7 startup and
rendering compatibility changes. It adds or modifies:

- Bounded completion reservations on the existing Delivery capacity, terminal
  completion results, and native wake failure shutdown.
- Cancelable handoff to a named successor under one shared deadline.
- Native normal-window placement across maximization and fullscreen.
- Indeterminate taskbar progress and explicit single-item recycle results.
- Search input accessibility, clear-action focus, and generated components.
- Installer waiting and shortcut ownership policies.
- Windows process creation with creation-time Job membership and joined output.

These changes include implementation and regression tests. Native platform
capabilities remain in the framework; cdust owns its product behavior.

## Repository and module identity

The maintained repository is `github.com/wsolarq11/viva`. `origin` points to this
fork; `upstream` points to `github.com/vivaui/viva`.

The fork retains the upstream Go module path `github.com/vivaui/viva` so that
upstream fixes and contribution branches do not require import-path rewrites.
Applications select this repository with a versioned remote `replace` in their
own `go.mod`, mapping that module to `github.com/wsolarq11/viva` at an immutable
commit-derived version. The application records its checksums in `go.sum`.
This is the maintained dependency policy, independent of a local checkout or
`go.work`; verify application builds with `GOWORK=off`.

Resolve the canonical version using `go list -m -json
github.com/wsolarq11/viva@<commit>`, then use that returned version in the remote
replacement. Never point a committed dependency at a local directory or a
moving branch. Upstream version tags do not identify fork-specific changes.
Existing upstream CLI installation and release instructions describe upstream
artifacts; a Go module dependency does not require publishing those CLI assets.

## Maintenance and validation

Keep fork-specific changes reviewable against upstream and integrate upstream
fixes with regression tests. Contributing changes upstream is optional and does
not gate maintenance of this fork. Follow the checks in [CONTRIBUTING.md](CONTRIBUTING.md).
Record failures, skipped checks, and the actual desktop combinations tested.
Do not treat a successful push as a passing CI run or a module release.

Fork CI operation and publishing safeguards are documented in
[CONTRIBUTING.md](CONTRIBUTING.md#running-ci-in-a-maintained-fork). The optional
upstream contribution roadmap is in [docs/fork-contributions.md](docs/fork-contributions.md).
