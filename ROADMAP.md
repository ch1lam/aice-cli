# Roadmap

AICE aims to help developers maintain software over years, with code quality
as the main measure of progress: correctness, readability, useful tests and
the ease of future changes. Models increasingly do the maintenance while
people set direction and spot-check. AICE's focus is keeping a project's
intent, code, tests and documentation consistent as it changes, so that after
many changes it is still safe to modify. The principles are in
[Design](docs/design.md#design-philosophy).

This roadmap describes priorities and direction, not release dates or available
features. The [README](README.md#current-capabilities) describes current
capabilities; [Releases](https://github.com/ch1lam/aice-cli/releases) records
shipped versions.

## Available today

- A Go runtime with an explicit Agent Loop, a TUI and a non-interactive CLI.
- Multiple model providers, file and shell tools, MCP and Agent Skills.
- Saved sessions, branches, context compaction and tool permission checks.
- Background commands and subagents: background by default, forks of the
  conversation, follow-up messages and git worktree isolation.
- Web, browser and desktop integrations with documented platform limits.
- An [ACP frontend](docs/acp.md) (`aice acp`) for editors and evaluation harnesses.
- [Harbor runs](docs/evaluation.md) through the ACP frontend, paired comparison
  of two builds with repeated runs, single-decision replay from recorded
  Sessions, and Go and Python [maintenance tasks](docs/evaluation.md#maintenance-tasks)
  whose steps build on the agent's previous result.
  These are evaluation assets, not evidence of superior generated-code quality.

## Near-term priorities

| Priority | Work | Evidence of progress |
| --- | --- | --- |
| Change-time consistency ([#4](https://github.com/ch1lam/aice-cli/issues/4)) | When a change alters behavior, find the documentation, comments, user-facing strings and test descriptions it makes false, with code evidence for each finding, and offer the person a short list to spot-check. | On replayed commits with known drift: recall, precision confirmed by human spot checks, and cost per change. |
| Milestone audits ([#4](https://github.com/ch1lam/aice-cli/issues/4)) | At a milestone or on request, audit a project for coupling between requirements and the code that serves them (an axiomatic-design matrix as a fitness function), text that only restates code, tests that lock implementation details or check nothing, and assumptions whose external conditions changed. Propose behavior-preserving steps, deletions first. AICE proposes structure for a user's project only after stating the need and trade-offs, and applies it with the user's consent. | Findings carry code evidence; precision from human spot checks; lines deleted against lines added. |
| Calibrated judgments and recorded decisions ([#4](https://github.com/ch1lam/aice-cli/issues/4)) | Keep cases with known answers for each model judgment AICE relies on, such as drift, misleading text and test distortion, and record people's decisions with the assumptions behind them in the project, so a later conflict can be classified as a code bug, stale text or a changed premise. | Agreement with human labels per judgment, measured again on each model; classification accuracy on seeded conflicts with and without recorded decisions. |
| Authentication and connection management | Replace duplicated provider/MCP login flows and cumbersome account menus with shared operations and a simpler entry point, preferring the provider's official SDK, then a maintained OAuth SDK that follows the provider's guide. | Supported official SDK flows take precedence; OAuth SDKs handle remaining protocol work; replaced paths and menus are removed. |
| Reliable everyday use | Close known gaps in sessions, cancellation, permissions and platform integrations. | Reproducible failures have regression coverage; platform claims have native verification. |
| Code quality evaluation | Evaluate feature work, bug fixes and behavior-preserving refactoring across successive changes with the Harbor [maintenance tasks](docs/evaluation.md#maintenance-tasks), including how much a refactoring forces the agent's own tests to change, and tasks seeded with stale documentation, misleading comments and requirements that reverse an earlier step. | Comparable runs retain model/settings, tests, diffs and human review; improvements survive the next requirement. |
| Maintenance workflows | Improve support for incremental refactoring, large codebase changes, and documentation restructuring and migration. | Representative tasks preserve behavior, keep changes reviewable and leave code and docs aligned. |

Known implementation gaps live in [Design](docs/design.md#known-discrepancies), with
reproduction and verification details in their owning guides.

## Next

| Direction | Intended outcome | Starting point |
| --- | --- | --- |
| Shared runtime across interfaces | Keep model calls, tools, permissions and history independent of presentation. | The ACP frontend is the first additional interface built on the existing application and interaction boundaries. |
| MCP specification alignment | Register OAuth clients through Client ID Metadata Documents, and load server-provided Skills over MCP through the existing Skill trust path. | CIMD needs a hosted HTTPS client document and fixed loopback redirects; Skills over MCP waits for Go SDK support of `skills/list`/`skills/get`. See [MCP](docs/mcp.md). |

## Longer term

- **Cloud agent bot.** Run maintenance tasks through a hosted interface using the
  same runtime. Remote execution needs explicit workspace isolation, credentials,
  permissions, resource limits and recovery before it is ready for users.
- **Harness self-improvement.** Let AICE diagnose and propose improvements to its
  own harness. Changes must be tested and evaluated before adoption, with a
  review and rollback path. A first step is to re-evaluate, on each new model,
  the mechanisms that compensate for model weaknesses and remove those that no
  longer help.

Interfaces beyond the TUI, CLI and ACP, cloud operation, integrated debugging
infrastructure and autonomous harness improvement are not shipped capabilities
today.

## Help shape the roadmap

[Open an issue](https://github.com/ch1lam/aice-cli/issues/new/choose) with a
concrete maintenance problem, a representative workflow and how success could
be checked. English and Chinese are welcome. Discuss substantial changes before
implementing them; see [Contributing](CONTRIBUTING.md).

Keep this file about remaining direction. Link accepted work to its issue or PR;
when it ships, update the relevant user guide and remove the completed roadmap
item. Keep implementation history in Git and release notes.
