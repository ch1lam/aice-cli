# Architecture

## Product boundary

AICE currently ships as a small coding harness: one Go module and binary,
with one AICE process; host tools may spawn subprocesses. This document describes
implemented boundaries. The [Roadmap](../ROADMAP.md) owns future product direction,
including additional interfaces and cloud operation.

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

These principles guide tradeoffs, not a frozen directory layout. Use the
[maintenance procedure](maintenance.md#resolving-discrepancies) when the intended
boundary and implementation disagree.

## Runtime flow

```text
cmd/aice → internal/app (composition and lifecycle)
  UI:       cli / tui / acp → interaction contracts → app operations
  Run:      agent → llm contracts → provider / api adapters
  Tools:    agent → injected Guard → built-in tools / run-local MCP catalog
  History:  synchronous recorder → app conversation → session JSONL
  Startup:  config + trust + skill → frozen configuration and prompt
```

The arrows describe calls, not imports. `agent` imports only `llm` among AICE
packages; its Guard, recorder and catalog are injected consumer-owned interfaces.
The Loop owns tool execution, steering, follow-up, retries and stopping. TUI owns
editing, local navigation and controller scheduling through `interaction`;
it does not own execution or durable history. See [Runtime contracts](contracts.md).

`app` freezes settings for each Run and owns resource preparation and cleanup.
Its conversation state owns the writable Session, paired history and accepted
pending inputs. Durable writes are serialized separately from short side-snapshot
reads. Compaction and branch changes rebuild derived context; ordinary appends
publish new complete message groups. The history picker caches immutable prose,
not writable stores or another transcript. See [Sessions](execution-sessions.md).

Settings, slash commands and login call application operations. Config owns
source precedence and locked partial writes; app owns prepare/save/publish and
resource revisions; TUI owns drafts and display. External setup and credential
writes can partially succeed, so their outcomes remain distinct from preference
commits. See [Configuration](configuration.md).

Optional capabilities retain their own owners:

- Web: app selects a source through the pure `web` resolver and constructs its
  backend. Provider wire data stops in the adapter; results use `evidence`.
  See [Web](web.md).
- MCP: app owns authorized reusable connections; each Run borrows them through
  a frozen catalog. The Loop loads complete schemas at tool-pair boundaries.
  Guard validates bound identities before dispatch; Session retains bounded
  results for local readback. See [MCP](mcp.md).
- Computer Use: an application of MCP. The `desktop` preset installs the pinned
  Cua Driver and writes the ordinary `user:cua` service; Cua owns its runtime,
  permission mode, sessions and input. See [Computer Use](desktop.md).
- Browser: an application of MCP. The `browser` preset writes the ordinary
  `user:browser` service for the pinned agent-browser; agent-browser owns its
  sessions and browsers. See [Browser](browser.md).

## Package map

| Package | Ownership |
| --- | --- |
| `cmd/aice` | Minimal process entry point |
| `internal/buildinfo` | Build-stamped version shared by CLI, updates, and protocol client identity |
| `internal/app` | Composition root, lifecycle, prompt assembly, Sessions, Agent-event translation, interactive commands |
| `internal/cli` | Cobra commands, flags, validation, exit behavior |
| `internal/tui` | Bubble Tea presentation and interaction-event rendering |
| `internal/acp` | Agent Client Protocol frontend over stdio: maps `interaction` events, Guard asks and Session switches to ACP; SDK types stay here; [ACP](acp.md) |
| `internal/interaction` | Frontend-neutral capability set (`Frontend`), active-run, event, command and panel, settings and structured details, question, and input-mailbox contracts |
| `internal/agent` | Agent Loop, retries, tool lifecycle, Agent events |
| `internal/media` | Shared image decoding, conversion, validation, resizing, original retention and coordinate descriptions |
| `internal/mcpclient` | One stdio/HTTP transport: SDK decoding and typed mapping, exact schema/structured JSON, bounded discovery/results, invalidation, cancellation and cleanup |
| `internal/mcpauth` | OAuth discovery, registration, PKCE exchange and refresh protocol; app/config own user flow and persistence |
| `internal/llm` | Canonical messages, models, usage, streams, context estimates |
| `internal/api/{anthropic,openairesponses,openaicompletions}` | Protocol translation around official SDKs |
| `internal/api/streamcore` | Protocol-neutral streaming mechanics shared by adapters |
| `internal/provider/*` | Model catalogs, credentials, defaults and provider compatibility; `provider.Route` gates each request (identity, catalog model, API, content) and dispatches by API; [configuration](configuration.md) |
| `internal/tool` | Host tools, background tasks, the subagent tool, web tools, questions, Skills and MCP discovery/result adapters; [execution guide](execution-sessions.md#tool-execution-boundary) |
| `internal/evidence` | Leaf source/evidence contract retained as tool-result metadata; deterministic source IDs, validation, cloning |
| `internal/web` | Provider-neutral search/fetch requests and results, classified errors, domain policy, pure source resolver, deterministic model rendering, shared search-service HTTP and evidence normalization |
| `internal/web/exa` | Exa Search REST adapter: wire types, the search `type` option, error-body messages, result and cost mapping into evidence |
| `internal/web/deepseek` | DeepSeek Search API adapter: wire types, domain constraints as query operators, normalization into evidence |
| `internal/web/httpfetch` | Page fetcher: URL policy, IP-literal checks, standard-transport proxy/DNS/dialing, bounded redirects and bodies, HTML-to-Markdown extraction |
| `internal/guard` | File/command/network policies, identity-bound MCP permissions, transient grants and allow/ask/deny decisions |
| `internal/classify` | Auto mode action classifier: reasoning-blind request/verdict contract, nonce-framed two-stage prompt, labeled evaluation cases and scoring; `internal/app` routes auto mode decisions to it |
| `internal/session` | Versioned JSONL replay, tree navigation, compaction context |
| `internal/trust` | Protected-resource discovery and global Trust decisions |
| `internal/skill` | Agent Skill discovery, SKILL.md parse, source layering, embedded builtins |
| `internal/config` | Instance-local Viper precedence, effective snapshots, and locked atomic preference/credential persistence |
| `internal/lockedfile` | Cross-process OS file locks with bounded waits and atomic file replacement, shared by config and Trust |
| `internal/deps` | Verified ripgrep, Windows Git Bash, pinned agent-browser and Cua provisioning |
| `internal/desktop` | Computer Use preset: the `cua-driver mcp` service definition and Cua's macOS permission flow; [Computer Use](desktop.md) |
| `internal/browser` | Browser preset: the `agent-browser mcp` service definition, its window/target choices and session close; [Browser](browser.md) |
| `internal/update` | Checksum-validated GitHub release updates |
| `internal/hostpath` | Host path canonicalization, comparison keys, membership, tilde expansion, slash-normalized display |
| `internal/jsonutil`, `internal/apitest` | Focused shared JSON and test infrastructure |
| `internal/utf8text` | Byte-bounded UTF-8 prefixes shared by tool output and web evidence |

Create a package only when implementation requires it. Avoid vague packages
such as `core`, `types`, `services`, `utils`, or `helpers`.

## Dependency and ownership rules

- `cmd/aice` delegates assembly to `app`; CLI and TUI use application capabilities.
  Dependencies are constructor-wired, with no mutable service registry, service
  locator, `init()` wiring or DI framework. Fixed private dispatch tables are data.
- Interfaces belong to consumers. Constructors normally return concrete types;
  factories may return the consumer capability they select. Create a package only
  for a distinct responsibility, not to make a diagram symmetric.
- `agent` does not import UI, concrete tools, Session storage, provider SDKs or
  `guard`. Non-empty tools and dynamic catalogs require an injected Guard.
  The recorder persists accepted source messages before dependent effects.
- `llm` owns canonical messages, usage and thinking semantics. Providers own model
  catalogs, capabilities and credentials; `api` owns SDK/wire translation.
  Provider packages do not import `agent`. App selects Session routing identity;
  providers encode it on the transport.
- Sessions are the sole durable transcript. Context, history search and display
  are derived views. Do not merge states with different publication or invalidation
  boundaries merely because their fields look similar.
- Host tools inherit process privileges. Guard checks calls; Trust gates project
  inputs. Neither is an OS sandbox. See [execution boundary](execution-sessions.md#tool-execution-boundary)
  and [Project Trust](project-trust.md).
- Prefer the standard library. New direct dependencies require a concrete reason,
  maintenance/license review and explicit user approval. Versions live in
  [go.mod](../go.mod), not duplicated catalogs in these guides.

### SDK and authentication integration

Use the provider's official SDK first when it exposes the required capability
and documents that integration, including coding-plan or subscription access.
Reuse an existing provider SDK dependency before adding another implementation.
Check login/token exchange, refresh and inference separately: accepting a bearer
token for inference does not establish that an SDK implements account login.

When the provider SDK lacks the required authentication capability, use a
maintained OAuth SDK following the provider's official integration guide. When
no official guide exists, use the established primary integration as a pinned,
attributed reference and keep its provider-specific differences in a thin
adapter. Do not claim official support for such a reference. MCP protocol and
authorization use the official MCP SDK wherever it provides the needed behavior.

App owns login coordination and credential publication; presentation stays in
the UI, persistence in config, and provider-specific wire details at the provider
boundary. Existing login/menu interactions are replaceable, not compatibility
requirements. Share concrete authentication operations rather than creating a
service registry or a second runtime.

When replacing an implementation, update its callers and delete the superseded
path, adapters, fallback switches and obsolete tests/documentation in the same
change. Do not maintain parallel implementations for old AICE behavior. An
upstream protocol version required by a current integration is handled through
the current SDK's supported API, not by pinning the whole application to an old
SDK or rebuilding that protocol in AICE.

Direct dependencies in [go.mod](../go.mod) and their reason:

| Dependency | Reason / license |
| --- | --- |
| `github.com/anthropics/anthropic-sdk-go` | Anthropic Messages protocol adapter; MIT |
| `github.com/openai/openai-go/v3` | OpenAI Responses and Chat Completions protocol adapters; Apache-2.0 |
| `github.com/modelcontextprotocol/go-sdk` | Protocol transport behind `mcpclient`; Apache-2.0/MIT transition, see Cua provenance below |
| `github.com/coder/acp-go-sdk` | Agent Client Protocol types and stdio connection, confined to `internal/acp`; Apache-2.0 |
| `github.com/creativeprojects/go-selfupdate` | GitHub release lookup, checksum validation and executable replacement in `internal/update`; MIT |
| `github.com/Masterminds/semver/v3` | Release version parsing and comparison in `internal/update`; MIT |
| `github.com/spf13/cobra`, `github.com/spf13/pflag` | CLI commands and flags; Apache-2.0, BSD-3-Clause |
| `github.com/spf13/viper` | Instance-local settings precedence registry; MIT |
| `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`, `charm.land/glamour/v2`, `github.com/charmbracelet/x/ansi` | TUI runtime, input widgets, layout, Markdown rendering and ANSI-aware width/truncation; MIT |
| `github.com/yuin/goldmark` | Markdown structure, including nested/streaming code blocks; MIT |
| `mvdan.cc/sh/v3` | Bash AST for command and path checks; MIT |
| `gopkg.in/yaml.v3` | Agent Skill frontmatter; MIT |
| `golang.org/x/text` | Unicode normalization for read-path matching; BSD-3-Clause |
| `golang.org/x/image` | BMP/WebP decoding; BSD-3-Clause |
| `golang.org/x/net` | HTML parsing, charset and IDNA; BSD-3-Clause |
| `golang.org/x/sys` | Windows file locks and process control, platform-specific Cua installation; BSD-3-Clause |

Imported resources retain source/commit and license notices. Helper provenance
is owned by [agent-browser VENDOR.md](../internal/deps/agentbrowser/VENDOR.md)
and [Cua VENDOR.md](../internal/deps/cua/VENDOR.md). AICE remains Apache-2.0.

## Skills

`skill` scans and parses built-in, user and trusted-project resources through
one path. App supplies roots, resolves same-name priority (project > user >
builtin), and injects only names/descriptions into the initial prompt.
The `skill` tool loads the parsed body on demand; explicit slash selection is
Guard-checked by app before input admission and retained in the user message.
TUI never reads Skill files. Host Skill directories receive read-only resource
access through Guard, without bypassing sensitive-file rules.

Formats, limits and user paths live in [Agent Skills](configuration.md#agent-skills).
Helper reference material is not a second independently scanned catalog. No hot reload or Loop
middleware is implemented.

## Planned extensions and restraint

Plan mode and memory remain unimplemented product scope. `/btw` is a
tool-free side conversation, not a subagent executor. [Subagents](execution-sessions.md#subagents)
are one level deep and may run in the background. A writer works in its own git
worktree and returns its changes as a branch, or shares the workspace, where one
file has one writer at a time. A child starts fresh or forked from the parent's
conversation. `send_message` steers a running background child or continues
a finished one with its Session; children do not survive
the process, and custom agent definitions are not implemented.
[Background tasks](execution-sessions.md#background-tasks) run shell commands
and background subagents. A finished one reaches the model as a notification
the Loop takes at its next boundary; `--print` and ACP turns wait for running
subagents, and an idle TUI starts a run for it. Provider-hosted web search
is enabled per request for catalog models that declare it and runs outside the
Guard; Exa and DeepSeek are the search service adapters, and there is no
execution-error failover. See [Web](web.md).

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
