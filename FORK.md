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

This initial source publication retains the upstream Go module path
`github.com/vivaui/viva`. No fork module version has been released. An independent
module identity and release pipeline must be established before downstream
applications can lock a published fork version. Existing upstream installation
and release instructions describe upstream artifacts.

## Maintenance and validation

Keep fork-specific changes reviewable against upstream and integrate upstream
fixes with regression tests. Contributing changes upstream is optional and does
not gate maintenance of this fork. Follow the checks in [CONTRIBUTING.md](CONTRIBUTING.md).
Record failures, skipped checks, and the actual desktop combinations tested.
Do not treat a successful push as a passing CI run or a module release.

The inherited release, website, mirror, and issue workflows still describe
upstream infrastructure. Publishing fork releases or using those integrations
requires adapting and validating them for this repository.
