# Contributing to gorm-cubrid

## Pull request preparation and writing

- Before starting, verify the repository's current default branch (`main`), the owning issue/assignee, and existing open or recently merged PRs. Keep one coherent, independently reviewable change; coordinate overlap instead of duplicating work or rewriting a contributor's branch.
- Open ready PRs against the current default branch. A maintainer-approved release/backport or other integration branch is an explicit, documented exception. If work depends on an unmerged PR, keep it local or draft, name the prerequisite, and rebuild/rebase on the updated target after it merges (including squash merges); check the actual diff and rerun applicable final-head checks before requesting review.
- Follow this repository's existing PR title convention. Describe the concrete behavior or outcome in plain English, not a vague update, internal task ID, unexplained acronym, or agent narration.
- Write a concise, self-contained body: problem and before/after behavior, why the approach is needed, focused changes and non-goals, related issue/acceptance criteria and dependencies, and user-facing compatibility/risk when relevant. Use a closing keyword only when the change actually completes its linked issue.
- Report commands actually run, observed results (including failures/skips), applicable versions and final-head CI links; identify unrun checks and remaining limitations. Distinguish offline/mock checks from real system evidence. Never invent test, review, or approval results, or mark pending work complete. Disclose material agent involvement and actual human verification without generated boilerplate.
- For feature proposals, claimed gaps or significant design changes, separate observed behavior from inference. Test the strongest plausible existing alternative or counterexample, using the actual supported environment for environment-dependent claims where feasible. Prefer the least new contract; stop implementation and correct the issue if its premise is disproved.
- For maintainer-directed changes that add a stable public contract, runtime dependency, or material compatibility/support commitment, record the user need, alternatives, continuing maintenance cost and an explicit local product decision before implementation. Triage or green CI is not product approval; research is not implementation authorization. This does not restrict human-led outside contributors from proposing changes under local contribution rules or add a blanket approval gate for ordinary fixes.
- For a bug fix, include the minimal reproduction and a durable regression check when feasible, or explain why not. Report the environment and classify product, upstream/server or environment limitations; do not hide failures through broad skips or suppressions. For claims about another project, link its evidence as context; keep acceptance, validation and ownership local.
- If adding temporary tooling, identify its purpose, owner, local issue, evidence location and removal/review trigger. Prefer one-off manual execution over permanent CI for one-off work; justify new ongoing CI/test cost. Preserve stable supported tools and existing required checks.
- Before readiness and merge, recheck the base, head, focused diff, dependencies, actual CI/review results and unresolved findings. A skipped/stale/rate-limited bot review is not evidence of review. Preserve the repository's existing CI, security, contributor, independent review and release requirements; this guidance adds no new required check or merge authority.

For issues, use clear type-only titles (`feat:`, `bug:`, etc.) without module scope and state observable acceptance criteria. PRs and commits use the repository's Conventional Commits/CI rules; the squash-merged PR title becomes the `CHANGELOG.md` entry, so do not edit `CHANGELOG.md` in a PR (see [the release process](docs/RELEASE_PROCESS.md)). Read [AGENTS.md](AGENTS.md) for this repository's review guidance.

Thank you for your interest in contributing!


## Suggest improvements and credit problem discovery

You do not need to author code to make a valuable contribution. Found
confusing documentation, a missing test, surprising behavior, an awkward
developer experience or a possible improvement? Choose **Improvement Idea**
from [New issue](https://github.com/cubrid-lab/gorm-cubrid/issues/new/choose).
Describe what you noticed; a solution, exact cause, reproducible test and
acceptance criteria are **not prerequisites for reporting**. Maintainers
triage duplicates, risk, priority, scope and checkable implementation criteria.

Use the owning repository and avoid sensitive data, private logs, and
unreported security vulnerabilities in public issues. A new suggestion
does not waive compatibility, security, CI or release constraints. Small
self-contained PRs need no *extra* issue solely for process when this
repository's existing implementation policy allows direct PRs; coordinate
with current owners and overlapping PRs.

When a community report leads to a PR, reviewers should link the source
issue and recognize a **verified reporter as the reporter**, not the code
author. Retain separately verified PR author/co-author credits according
to the project's curated release-note rules. If appropriate, name the
reporter separately (`reported by @handle`), without inventing authorship,
mistaking bots for people, or adding mandatory attribution boilerplate.

## Requirements

| Tool | Version | Purpose |
|---|---|---|
| Go | 1.21+ | Build and test |
| Git | any | Version control |
| CUBRID | 11.4 (as CI) or 11.2 | Integration tests only |
| Docker | any | Integration tests via `docker-compose` |

## Getting Started

```bash
git clone https://github.com/cubrid-lab/gorm-cubrid.git
cd gorm-cubrid
go mod download
```



## Reproducible development setup

Before changing code, follow [the repository-specific development setup](docs/DEVELOPMENT_SETUP.md) and [ADR 0005](docs/adr/0005-development-setup.md). Start from the committed language-native manifest and a **clean checkout**, run non-mutating local checks, and record the actual toolchain and results. Do not interpret a mock suite or missing/fully skipped integration tests as real CUBRID verification, and do not alter Go module imports, GORM API or driver dependency bounds or release tooling to work around an unverified local setup issue. The setup ADR is Proposed and awaits review.

## Test-driven implementation

For bug fixes or behavioral features, start from a reviewed interface/SQL/transaction design. Use the [TDD decision](docs/adr/0004-test-first-development.md): **Red** (run a new focused test and capture the genuine target failure), **Green** (smallest production change passing that test), **Refactor** (rerun related tests and final PR CI). In the PR description record the failing assertion/error **actually observed**, the passing assertion, which regressions ran, and whether real CUBRID validation ran or remains unverified. A mock-only pass cannot establish server compatibility; the exact release candidate still requires full live DB validation. No deliberate failing tests or skipped release checks may be left to satisfy the TDD process. For documentation and upstream feasibility work, describe the design/probe evidence rather than forcing an irrelevant Red test. The ADR and design contracts are proposals until reviewed and accepted.

## CUBRID correctness and regression evidence

For changes to GORM SQL/DDL, catalog and actual migration outcomes, read [this repository's engineering invariants](docs/ENGINEERING_INVARIANTS.md) **before** implementation and review. The requirements follow the GORM adapter and its own query/migration contracts, not another package's failure reports or test results. In the pull request, describe the behavioral invariant affected, the normal and failure cases tested, and which checks were offline, real CUBRID or independently compared with JDBC. State the exact CUBRID/runtime/driver versions and test outcomes when claiming database compatibility. **Do not mark tests as passed when they were skipped, missing or never executed.**

When a change alters what works on CUBRID, update the README sections "Requirements", "Supported Features" and "Known limitations", plus `llms.txt` and `docs/API_REFERENCE.md`, in the same PR. State only what a test or a recorded run on a named CUBRID version showed, not what another database does.

For documentation-only or nonbehavioral changes, explain why a database run is unnecessary rather than manufacturing an integration result. The final **release candidate** still follows the repository's full live-CUBRID release gate, separate from ordinary PR path optimization. These expectations supplement, and do not weaken, the established review/CI rules.

CI skips the Go tests, live tests included, when a pull request changes only the documentation files listed in [`scripts/ci_scope.py`](scripts/ci_scope.py). Any other path runs all of them, and so does every push to `main`. The **CI gate** job always reports the result.

## Running Tests

### Unit tests (no CUBRID server needed)

```bash
go test ./...
# or, with verbose output:
go test -v -race ./...
```

All offline tests must pass before submitting a pull request.
Target coverage: **90%+** for non-integration code.

### Integration tests (CUBRID server required)

Live tests are in `integration/`, a separate Go module so that the `cubrid-go` driver is not a dependency of the dialector. They run against the server named by `CUBRID_DSN` and fail, not skip, without one:

```bash
make test-integration
```

CI runs them against `cubrid/cubrid:11.4` on every push to `main` and on every pull request to `main` that changes more than the documentation files listed in [`scripts/ci_scope.py`](scripts/ci_scope.py). That does not validate GORM features without a test there, or other CUBRID versions.

## Code Style

- Format: `gofmt` / `goimports` (run before every commit)
- Lint: `go vet ./...`
- No external linters are required, but the CI gate enforces `go vet` clean output

```bash
make lint   # runs go vet
make fmt    # runs gofmt -w
```

## Commit Messages

Follow the conventional commits style used in this repository:

```
<type>[(scope)][!]: <short summary>

[optional body]
```

Types: `feat`, `fix`, `perf`, `revert`, `docs`, `refactor`, `test`, `build`,
`ci`, `style`, `chore`. Add `!` for a breaking change.

PRs are squash-merged and, with the repository settings described in the
release process, the **PR title** becomes the commit subject on `main`;
`pr-title.yml` checks it. A PR created with GitHub's **Revert** button must be
retitled from `Revert "..."` to `revert: ...`. Release Please uses these titles to choose
the next version and write `CHANGELOG.md` (`fix:` patch, `feat:` minor,
breaking change minor while 0.x). See the [release process](docs/RELEASE_PROCESS.md).

Examples:
```
feat: add support for CUBRID ENUM type
fix: correct MODIFY COLUMN syntax for nullable columns
test: add integration test for AutoMigrate with associations
docs: update DSN format in README
```

## PR review outcomes

Use the same decision labels for every PR, whether human-authored or AI-assisted:

- **`APPROVE`** a reviewed, non-blocking change; optional suggestions can accompany approval instead of delaying it.
- **`REQUEST_CHANGES`** for an actionable must-fix defect, with the affected code and required correction clearly identified.
- **`COMMENT`** when asking a question or when a review is not yet decisive. The author cannot approve their own PR; never imply an AI review is an independent human approval.
- Code approval and GitHub Actions **run approval** are separate. `action_required`, pending, failed or stale required CI checks do not permit merge, even if a code review is approved. Confirm final-head CI, resolved blocking findings, applicable independent/security/integration requirements and the maintainer's merge decision before merging.

See [AGENTS.md — PR review outcomes](AGENTS.md#pr-review-outcomes-common-decision-rules). Existing repository-specific branch, release, security and required-review safeguards continue to apply.

This repository also follows the CUBRID Lab [PR review standard](https://github.com/cubrid-lab/.github/blob/main/docs/PR_REVIEW_STANDARD.md): check automated review results and reply to every review comment before merging, get an independent review for library code, public API, CI/publish workflows and release notes, and never approve your own PR. Where another rule in this guide asks for less, the standard applies.

## Pull Request Review and Merge Policy

All contributors follow the same process regardless of whether they use
OpenCode, Codex, Claude Code, ChatGPT, Copilot or no AI tool. Keep a PR
focused, provide relevant tests and affected docs, and describe validations
not performed locally. **Required GitHub Actions CI** is the authoritative
test record for the final head; local runs are recommended but not an extra
merge gate. Oracle, Copilot and `agent-review` may help reviewers but their
results are advisory, not required tool-specific approvals. The responsible
maintainer checks correctness, tests, security, maintainability, CI and
outstanding review findings before merging. Changes affecting credentials,
workflow write permissions or release/publishing operations receive explicit
independent maintainer scrutiny. Existing branch protection and repository
test commands remain unchanged.

## Pull Request Checklist

Before opening a PR, please verify:

- [ ] `go build ./...` succeeds
- [ ] `go vet ./...` is clean
- [ ] `go test -race ./...` passes (all unit tests)
- [ ] New behaviour is covered by tests
- [ ] The PR title follows Conventional Commits; `CHANGELOG.md` is not edited
      (Release Please generates it)
- [ ] If adding a CUBRID-specific DDL behaviour, the reason is documented
      in a code comment (CUBRID does not always match MySQL/PostgreSQL syntax)

## Temporary scripts and one-off tooling

Run a one-off repair, investigation or migration from a scratch directory
instead of committing it. Commit it only when it has to be repeated, reviewed
or tested. Tests, compatibility code and release tooling in active use are not
temporary, however rarely they run.

A temporary file states these facts at its top or in the document that explains
it:

- **Purpose and scope:** what it does, and the GORM, Go and cubrid-go versions
  and callers it affects.
- **Owner and issue:** who decides about it, and the issue in this repository.
- **Removal event:** the release, date or condition after which it is reviewed.
- **What stays:** the evidence to keep when it goes, such as a type mapping or
  database test, a migration record or a corrected release note.

When the event happens, the owner records *remove* or *keep until …* in that
issue. If it is closed, open a new one. Before removing the file, check its
callers, tests, CI, documentation and the published releases that refer to it.
Do not add a scheduled job or a required check for a one-time task.

**Example:** `scripts/reconcile_historical_release_bodies.py` was written to
repair old GitHub Release descriptions, and is kept while the release process
uses it. Its record is at the top of
[HISTORICAL_RELEASE_BODY_REPAIRS.md](docs/HISTORICAL_RELEASE_BODY_REPAIRS.md).

## Reporting Issues

When reporting a bug, please include:

- Go version (`go version`)
- CUBRID server version
- GORM version (`go list -m gorm.io/gorm`)
- Minimal reproduction snippet
- Full error output or stack trace

## Architecture Notes

See [CLAUDE.md](CLAUDE.md) for a detailed breakdown of the package architecture,
CUBRID-specific gotchas, and overridden Migrator methods.


## Issue handoff and development progress

Use the issue and PR's actual state as evidence. Classification, authorization,
implementation, review and completion are **different decisions**:

1. **Intake / triage:** A newly filed issue starts with `status: needs triage`.
   Check evidence or reproduction, duplicate open/closed issues and overlapping
   PRs, repository scope, type, priority, size, dependencies, and verifiable
   acceptance criteria. A maintainer removes the intake label only after
   confirming the saved GitHub metadata. Do not infer priority, size, or triage
   completion automatically from the title or an AI suggestion.
2. **Ready:** Triage completion alone does not authorize development. Record
   the Ready decision in the issue only when the intended outcome and non-goals are bounded, blockers
   have been resolved, and any repository-specific product, architecture,
   safety or compatibility decisions have been accepted. Unresolved research
   remains investigation; blocked work records its dependency and next action.
3. **In Progress:** Before maintainer-directed or autonomous implementation,
   identify the actual implementer in the GitHub Assignee field, check whether
   another open PR already owns the change, and link the implementation PR to
   its issue. Human-led outside contributors may propose a change on an
   unclaimed issue without prior assignment or an AI-tool-specific approval;
   coordinate with existing assignees and follow the local contribution rules.
4. **In Review:** A PR is in review only when its scoped change and verification
   evidence are available. Check the required CI on the final PR head, test
   coverage appropriate to the risk, unresolved review findings and any
   repository-specific independent review or live-system validation. A bot
   review or passing CI cannot replace an outstanding product/safety decision.
5. **Done:** Record the actual disposition: a merged and validated change,
   a completed investigation with evidence, or an explained duplicate/not-
   planned closure. Use an issue-closing PR keyword only if merging actually
   satisfies its acceptance criteria. A merged PR is not proof that any
   deferred integration, fault, security or release verification has passed.

**Tracking without boards:** GitHub Issues and pull requests are the only
workflow tracker. The sole lifecycle label is `status: needs triage` for
unreviewed intake. Once triage is completed, remove that label after checking
the actual saved issue metadata; do not create `status: ready`, `status: in
progress`, or other duplicate workflow labels. Record the **Ready** decision,
remaining dependencies, and next action in the issue. For **In Progress**,
identify the actual implementer using Assignees and add a concise start/handoff
comment; link the working PR when it exists. **In Review** is visible from the
linked open, non-draft PR and its actual review/check status. A **Blocked**
issue records the blocker, responsible party, and unblock condition in a
comment. **Done** is the issue's Closed state with the recorded validated
outcome or explained disposition, not merely the existence of a merged PR.
Do not configure or depend on GitHub Projects/boards. Priority measures impact,
and size estimates effort; neither represents work-in-progress.
This guidance introduces no new automated merge gate and does not supersede
this repository's design, testing, security, or release requirements.

## Human-led and bounded autonomous contributions

Human-only and human-directed AI-assisted contributions are equally welcome under the existing unclaimed-work path; no agent tool or tool-specific reviewer is required.

`good first issue` and any newcomer-reserved task are exclusively for human-led contributors, including people who direct AI assistance. Autonomous agents (external or maintainer-operated) must never claim, comment on, edit, assign, relabel, close, implement, submit PRs for, or otherwise take over or bypass existing newcomer-reserved issues. There are no exceptions, even with specific maintainer authorization. Human maintainers manage any newcomer issue lifecycle; agents may discover and report new opportunities without taking ownership or touching existing newcomer-reserved issues.

External or maintainer-operated autonomous agents may participate only on explicitly authorized, narrowly scoped, non-reserved local issues with an accountable human operator and a verified GitHub assignee. Check ownership and overlapping PRs, record acceptance criteria, affected files, non-goals and stop conditions before work, and stop when scope, permission, safety or evidence is uncertain. This is not authorization for other work, workflow privileges, merge or release. Report material agent involvement, actual checks and results, omitted checks, residual risks and the extent of human verification truthfully. No evaluation score or author/self-review replaces applicable CI, independent review or required human approval; a separate agent review may satisfy an existing independent-review requirement only where local policy permits, never a required human approval.

Preserve GORM and database/sql contracts, schema reflection, migrations, SQL generation, error/result mapping and live checks where applicable. Existing local engineering, testing, security, review and release requirements remain unchanged. Record and review actual evidence from a bounded pilot before expanding autonomous participation.
