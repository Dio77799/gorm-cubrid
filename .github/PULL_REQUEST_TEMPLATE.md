<!-- Title: `type: description` or `type(scope): description`, for example
`fix: count only written rows after a failed upsert`. The "PR title" check enforces
this, and Release Please builds the version and CHANGELOG.md from it, so do not edit CHANGELOG.md.
See CONTRIBUTING.md#commit-messages. -->

## Summary

<!-- The problem and why it matters, in plain words. For a behavior change, fill in both lines;
otherwise delete them. -->

Before:

After:

## Changes

<!-- What changed, and what you left out on purpose. If the generated SQL or DDL changes, show it.
For a public API, dependency or breaking change, link the maintainer's decision, or say that it is
pending. -->

-

## Validation

<!-- Results of `make check` (fmt + vet + test), and the checks you did not run and why. For a fix,
name the test that failed before the change, or say why there is none. For SQL, migration or
transaction changes, add the live result with the CUBRID, Go and cubrid-go versions; mocked tests
do not show it. See docs/ENGINEERING_INVARIANTS.md. -->

-

## Related issues

<!-- "Closes #N" only for an issue in this repository that this PR completes; otherwise "Refs #N".
If an open PR overlaps, add "Supersedes #N", "Depends on #N" or "Parallel to #N" and the reason. -->

<!-- If an AI agent did material work, say what it did, what a person checked,
and who is accountable. Autonomous agents never take `good first issue` work. -->
AI agent involvement (write "none" if there was none):
