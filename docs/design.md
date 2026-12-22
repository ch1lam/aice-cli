# Design

AICE is one Go module and binary with one AICE process; host tools may spawn
subprocesses. The [Roadmap](../ROADMAP.md) owns future product direction.
Package ownership is stated in each package's doc comment, and the boundaries
that code can check are enforced by [repository checks](../internal/repocheck).

## Design philosophy

Keep the next change understandable. The default is to add behavior in its
owning package and wire it through an existing boundary. An interface earns
its place when a real consumer needs substitution or testing; a package earns
its place when it owns a distinct responsibility. Neither a growing file nor
an upstream framework is by itself a reason to add another architectural layer.

Preserve these properties because they make failures and changes traceable:

- **Visible control flow:** one place decides what runs next and when it stops.
- **Explicit ownership:** a maintainer can identify who creates, mutates, cancels,
  and closes each resource.
- **Recoverable history:** summaries and presentation can be rebuilt without
  destroying the original interaction.
- **Local change:** provider quirks, UI behavior, and host execution remain at
  their boundaries.
- **Requirement-led extension:** a product need justifies new machinery; a
  possible future feature does not justify building it today.

The maintainer of a codebase, including this one, is increasingly a model
that changes code cheaply but sees a bounded context and keeps no memory
between Sessions, while people set direction and spot-check. Maintainability
means that such a maintainer can make a local change safely, and that this
still holds after many successive changes. Code, tests, documents and comments
are all claims about the system; they decay unless something verifies them
again. The scarce resource is the cost of verifying a change, not of making
it, so these properties also hold:

- **Executable truth:** a fact that code can check is checked by code, not
  kept in sync by hand. Prose keeps what code cannot show: intent and
  trade-offs, contracts, and assumptions about external conditions with what
  would invalidate them. Text that only restates code is deleted; added text
  earns its place.
- **Change-scoped verification:** a change corrects the text it makes false,
  in documents, comments, user-facing strings and test descriptions, in the
  same change. Drift follows changes across documents, so routine checks are
  scoped to what a change touches; whole-project audits are for milestones.
- **Evidence over procedure:** a gate checks the evidence a change leaves
  (tests, checks, the claims it changed and why), not the steps that produced
  it. A model judgment is calibrated against cases with known answers before
  it gates anything, and again when the model changes.
- **Project state in the repository:** decisions, contracts and known
  discrepancies that must outlive a Session live in the project's files, where
  people, models and other tools read the same facts. Integrations along the
  software lifecycle connect through MCP or ACP rather than a private store or
  service.
- **Work that compounds:** prefer mechanisms that more capable models make
  more valuable (verification, evidence, recorded decisions) over mechanisms
  that compensate for a current model weakness. A compensating mechanism
  states the weakness it assumes so a later model can be tested without it.

These principles guide tradeoffs, not a frozen directory layout. When the
intended boundary and the implementation disagree and the intent is unclear,
the owner decides; record an unresolved case under Known discrepancies.

## Before adding a capability

Before adding a capability, ask three questions. Would a more capable model
make it more valuable or redundant? Does it reduce drift between intent,
code, tests, documents and external conditions, or only produce more code?
Must AICE own its state and verification, or can it connect through MCP or
ACP? A concrete requirement must justify extensions to Loop semantics, message/Session
types, permissions or state ownership. Use existing boundaries first. Plan mode
would need Guard enforcement; memory would need retention and retrieval rules.
No additional framework, plugin bus, public SDK, GUI/Web frontend, RPC layer,
second transcript store or sandbox manager is implied by the current design.
The ACP frontend is the standard headless interface: another `interaction`
consumer like the TUI, with no execution or history of its own. See [ACP](acp.md).

## Instruction text

Agent-facing prose earns its place only by measured effect. A blinded ablation
(2026-12, Sonnet workers, two real bug fixes reverse-applied, three runs per
condition, reference-guided judge from another model family) compared the full
former guidance (7.7 KB AGENTS.md, about 100 KB of architecture, contracts,
quality, collaboration and maintenance guides, Go skills) with domain-only text
and the short root AGENTS.md alone. Medians were 19.5, 19 and 18 of 20, below
the pre-registered two-point bar, and in 18 runs the maintainer guides were
opened once. Those guides were therefore deleted; their checkable rules live in
repository checks. The one measured difference was a behavior change that left
its user guide stale, which `Documented in` pointers in code now address.

## Known discrepancies

Open gaps between intended and actual behavior, with the evidence and what
would close each. Remove an entry once its fix and documentation land.

### Request rebuild in tool-catalog runs

The Loop fits output tokens to a full context estimate, ignoring earlier
provider usage, when result views changed the projection or the run has a tool
catalog. [`RebuildRequest`](../internal/session/run_config.go) recovers the
first condition from the Session, but no record says a catalog was present.
In an MCP-enabled run whose context has no bounded result view, a request near
the context window can therefore rebuild with a different output limit.
Recording the catalog flag in `run_config` would close the gap; it changes the
record content and is undecided.

### Hosted search keeps `web_search` in the system prompt

[Web](web.md#search-sources-and-priority) states that a model never sees both
search kinds. A request that enables hosted search drops the local `web_search`
definition in [`BuildRequest`](../internal/llm/request_build.go), but the
system prompt is assembled once from the run's tools and recorded in
`run_config`, so its tool list still names `web_search`. The tool's guidelines
name no tool and hold for both kinds; the remaining list entry matches the
hosted tool's name for OpenAI and Claude but not DeepSeek Flash's
`deepseek_web_search`. Deriving the prompt per request would close the gap; it
changes what `RebuildRequest` must reproduce and needs request-rebuild
boundary tests.

### Foreground bash with a backgrounded child

A foreground `bash` command that leaves a child running, such as
`sleep 8 & echo started`, fails about one second after the shell exits with
`exec: WaitDelay expired before I/O complete`: the child still holds the
output pipe, so [`Bash.Execute`](../internal/tool/bash.go) loses the output
already written and returns a tool error, and the child keeps running outside
any task. Observed on macOS with native Bash. Intended behavior is undecided:
returning the collected output and exit status, or rejecting `&` in favor of
[background tasks](execution-sessions.md#background-tasks). Either fix needs a
regression test for the output and the surviving child.

### File claims cover only writes the Guard can name

[File claims](execution-sessions.md#subagents) keep concurrent writers off a
file only for writes the Guard can name: `write`, `edit` and recognized bash
redirections, checked in [app/write_claims.go](../internal/app/write_claims.go).
A shell command whose writes it cannot name, such as a build, a test run, a
generator or `git checkout .`, can change a file another writer holds. This is
a known limit of the current design, not a bug to fix by deeper shell
analysis. Background `general` writers in a git repository avoid it by
running in a [worktree](execution-sessions.md#subagents) by default; the limit
remains for writers that share the workspace. The worktree check that keeps a
child out of the main workspace has the same limit: a command that writes
there through a path the Guard cannot name is not caught.

### Self-update OpenPGP dependency warning

`github.com/creativeprojects/go-selfupdate` imports the unmaintained
`golang.org/x/crypto/openpgp` package for its optional PGP validator
([GO-2026-5932](https://pkg.go.dev/vuln/GO-2026-5932)), so the package is linked
into `cmd/aice` and `govulncheck ./...` can report it. AICE's
[`newClient`](../internal/update/update.go) configures only
`ChecksumValidator` (SHA-256); it does not configure a `PGPValidator` or parse
PGP keys or signatures. Exploitability has not been established.

Keep the finding visible until an upstream release removes or replaces this
dependency, or a separately reviewed updater change does so. Preserve checksum
rejection and executable replacement tests; do not disable validation or
suppress the finding to make the scan pass.

### Composer click positioning and textarea capabilities

Composer clicks do not position the editing caret. The real terminal caret from
`textarea.Cursor()` remains the IME anchor. [Composer mouse handling](../internal/tui/composer_mouse.go)
and [file-label rendering](../internal/tui/composer_file_view.go) are the owners.

The pinned Bubbles textarea exposes coordinate APIs, but its hit testing and
wrapping work per rune and split emoji/combining graphemes, wrapped-CJK cursor
traversal is incomplete, and shallow copies share the viewport.
Reassess these dependency limits on upgrade; do not codify them as desired
regressions. File styling uses `PositionAt(0, y)` for row starts and measures whole
segments, avoiding horizontal per-rune hit testing.

Any future click positioning must preserve file/paste attachment identities and
verify wrapping, scrolling, trailing spaces, CJK, combining sequences, emoji and
real-caret/IME alignment. `SetValue` clears file-reference spans and is not a
cursor-only operation. No dependency fork or replacement editor is maintained.
