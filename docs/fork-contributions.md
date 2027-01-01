# Preparing upstream contributions

This fork is maintained independently. Upstream acceptance is optional; keeping
cdust on an immutable, tested fork dependency does not wait for an upstream
issue, merge, or release. No upstream issue or PR has been submitted for the
fork's initial capability bundle.

## Working agreement

Read the current [CONTRIBUTING.md](../CONTRIBUTING.md), the upstream
[issue-claiming guide](https://github.com/vivaui/viva/issues/3), and the official
[coding-agent guide](https://vivaui.dev/zh/docs/coding-agents/) before posting.
The framework/application boundary and required checks are owned by those
documents; this file only records this fork's contribution preparation.

The upstream guide explicitly asks for reusable window, input, rendering,
accessibility, and lifecycle capabilities in the framework. That supports the
direction of these changes; it does not establish agreement on any proposed
API or package. In particular, the process tools and named-successor protocol
need a package-boundary discussion before an implementation PR.

## Preparation order

| Contribution | Evidence to prepare | Review boundary |
| --- | --- | --- |
| Portable test fixtures | Failures on a clean upstream commit and corrected Windows/POSIX expectations | Separate permission semantics from file-save correctness; retain failure and cleanup assertions |
| Exact video clipping | Odd-column and odd-row masks preserve every pixel outside the mask | Native NV12 conversion and BGRA copy ownership; report GPU cost without tolerance-based masking |
| Window placement | Normal/maximized/fullscreen state plus logical and physical bounds; cross-process round trips | Discuss persistent placement API; do not claim mixed-DPI coverage from one display |
| Completion reservation | Queue-capacity refusal before work starts, cancellation, terminal consumption, wake failure | Reserve within the same capacity budget; distinguish completion consumption from producer exit |
| Named successor handoff | Fixed peer identity, cancellation before commitment, one deadline, release failure | Discuss whether this protocol belongs in singleinstance; unsupported platforms must be explicit |
| Progress, recycle, search | One observable behavior per proposal, matching generated templates where needed | Keep independent capabilities separate; actual recycle restoration and assistive technology need native evidence |
| Installer and process tools | Running-process policy, shortcut ownership, creation-time Job membership | Discuss tooling package scope; a single owned process is not an arbitrary process-tree sandbox |

Bug fixes should carry the smallest reproducer against upstream first. Public
API additions should start as one focused issue per responsibility, describing
the observable failure, desired guarantee, candidate API, alternatives, and
remaining platform questions. The initial combined fork commit is a preservation
point, not the proposed shape of an upstream PR.

## Issue and PR preparation

1. Search existing issues and read their complete discussion and assignment
   state. Prepare the proposed body locally for review before posting.
2. For a large change, request agreement on the contract and smallest package
   surface. Once an issue is suitable and unassigned, claim it using the
   upstream protocol and wait for the actual assignment confirmation.
3. Create a contribution branch from the then-current upstream main. Move only
   that issue's implementation and regression tests; do not include fork-only
   identity documents, publishing guards, or unrelated capabilities.
4. Follow upstream's commit conventions and link the real issue in the PR. Use
   a closing reference only when the PR actually resolves that issue.
5. For cdust-driven capabilities, reference the matching framework and cdust
   commits in both directions. Framework regression tests and application
   end-to-end evidence prove different parts of the contract. This follows the
   paired-contribution method described for Motty without claiming that cdust
   is Motty.
6. Run the upstream checks against the exact contribution branch, record
   benchmark/allocation or binary-size comparisons where required, and state
   platform exclusions. A fork-main check is not automatically a contribution-
   branch check.

## Coding-agent skill

The official skill is maintained at
[docs/skills/building-with-viva](skills/building-with-viva/SKILL.md), with its
companion [recipes.md](skills/building-with-viva/recipes.md). Install those two
files together using the coding-agent guide. Keep them aligned with the checked-
out framework version and read any repository instructions first. The skill
does not replace CONTRIBUTING, issue discussion, or real platform validation.
