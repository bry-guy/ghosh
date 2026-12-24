# ghossh

Read `docs/PLAN.md` first: decisions, layout, and what is left.
`spec/local-echo-hints.md` stands on its own: it must not mention ghossh. A needed
change to behavior goes into the spec in the same commit as the code.

- Build and test with `mise run build` and `mise run test`.
- Do not copy code from GPL projects (mosh, posh, mosh-rs).
- Nothing in the UI unless the user asked for it: no banners, underlines or status lines.
- Do not push or publish without Bryan's approval.
