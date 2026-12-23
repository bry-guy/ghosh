# ghosh

Read `docs/PLAN.md` first: design decisions, layout, and work items with checks.
The standard is `spec/local-echo-hints.md`; code follows the spec, and a needed
change to behavior goes into the spec in the same commit.

- Build and test with `mise run build` and `mise run test`.
- Do not copy code from GPL projects (mosh, posh, mosh-rs).
- Nothing in the UI unless the user asked for it: no banners, underlines or status lines.
- Do not push or publish without Bryan's approval.
