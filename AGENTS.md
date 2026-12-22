# AICE

AICE is a small coding harness: one Go module and binary, an explicit Agent
Loop, replaceable provider/tool/UI boundaries and append-only Session history.
`go test ./...` and `go vet ./...` must pass; `internal/repocheck` enforces
package boundaries, approved dependencies, formatting and documentation links.
Read a failing check's message rather than weakening the check.
A file with a `// Documented in docs/…#section` comment changes with that
section; `AICE_DOC_BASE=main go test ./internal/repocheck` checks it.

Rules no check can catch:

- The Agent Loop alone decides tools, steering, follow-up, retries and
  stopping. Never execute an incomplete or invalid streamed tool call.
- Session JSONL is the only durable transcript. Never rewrite source history
  or delete branches; compact only at complete tool-pair boundaries.
- Every tool execution goes through the injected Guard. Unknown tools ask,
  non-interactive asks fail closed, `--yolo` never lifts a deny, and the auto
  mode classifier never sees tool output.
- A change corrects the text it makes false (docs, comments, user-facing
  strings, test names) in the same change. When code and an owning document
  disagree and the intent is unclear, ask instead of rewriting the contract.
- Replace rather than wrap: delete superseded paths and their tests. Extend
  Loop control, message/Session types or permission scope only for a stated
  need.
- Default tests use fakes and read no credentials; real-provider tests need an
  integration build tag and an explicit opt-in.
- Other sessions may share this worktree: stage explicit files only, never
  `git add -A`, stash, reset or force-push, and commit only when asked
  (gitmoji + type + Chinese subject, one intent per commit).

User guides are indexed in [docs/README.md](docs/README.md); keep README.md and
README-zh.md in sync. Design direction and known
discrepancies: [docs/design.md](docs/design.md).
