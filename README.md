<h1 align="center">AICE</h1>

<p align="center">
  <strong>An open-source coding agent harness for long-term software maintenance</strong>
</p>

<p align="center">
  <a href="https://go.dev/"><img src="https://img.shields.io/github/go-mod/go-version/ch1lam/aice-cli" alt="Go version"></a>
  <a href="./LICENSE"><img src="https://img.shields.io/github/license/ch1lam/aice-cli" alt="License"></a>
  <a href="https://github.com/ch1lam/aice-cli/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/ch1lam/aice-cli/ci.yml?branch=main&amp;label=build" alt="Build status"></a>
  <a href="https://github.com/ch1lam/aice-cli/releases/latest"><img src="https://img.shields.io/github/v/release/ch1lam/aice-cli" alt="Latest release"></a>
</p>

<p align="center">
  <img src="./assets/aice-header.png" alt="AICE coding agent" width="900">
</p>

<p align="center">
  English · <a href="./README-zh.md">简体中文</a><br>
  <a href="#quickstart">Quickstart</a> · <a href="./docs/README.md">Documentation</a> · <a href="./ROADMAP.md">Roadmap</a> · <a href="./CONTRIBUTING.md">Contributing</a>
</p>

## Install

AICE ships as a single Go binary for macOS (Apple silicon), Linux and Windows. No Go toolchain
is needed to install a release.

macOS or Linux:

```sh
curl -fsSL https://raw.githubusercontent.com/ch1lam/aice-cli/main/scripts/install.sh | sh
```

Windows PowerShell:

```powershell
iwr -useb https://raw.githubusercontent.com/ch1lam/aice-cli/main/scripts/install.ps1 | iex
```

AICE provisions helper tools as needed; browser and desktop automation have
additional platform requirements. See [Installation](./docs/installation.md)
for details, manual downloads and source builds. Update with `aice update`.

## Quickstart

Open a terminal in your project:

```sh
cd /path/to/project
aice
```

1. Run `/login` to configure a provider using an API key or a supported subscription account.
2. Run `/model` to choose a model.
3. Enter a task, for example:

```text
Explain how this project is organized and where I should start reading.
```

- Add `@src/main.go` to reference a file; use `Ctrl+V` or `Alt+V` to paste an image with a vision model.
- While AICE works, press Enter to send a correction, Tab to queue a follow-up, or Esc to cancel.
- Use `/resume` to resume a session, `/settings` to change preferences, and `/help` or `?` for commands and shortcuts.

Interactive preference changes save to your user settings. On restart, flags,
environment variables or trusted project settings can override them; see
[configuration precedence and lifetimes](./docs/configuration.md#configuration-lifetimes).

After configuring a provider, use `--print` for non-interactive tasks or scripts:

```sh
aice --print "Summarize the changes in this repository."
```

Add `--output-format json` for NDJSON events or `--session <path>` to save or
resume a session. Print mode has no interactive approval prompts: in the
default auto mode the classifier decides eligible calls, and any call that would
still ask a person is denied. See [CLI options](./docs/configuration.md#command-line-options).

## Who is it for?

Developers and maintainers working on long-lived codebases. AICE aims to improve
code quality, with a focus on readability, testability and the cost of future changes.

| Work | Example request |
| --- | --- |
| Everyday development | “Implement this feature using the project's conventions, with tests and docs.” |
| Incremental refactoring | “Simplify this module while preserving its behavior, and verify it with tests.” |
| Large-scale refactoring | “Map the dependencies, plan the migration, and work through it in verified steps.” |
| Documentation maintenance | “Check the docs against the code, remove outdated content, and reorganize the guides.” |

## Current capabilities

AICE manages model calls, tools, context and sessions through a TUI and
non-interactive CLI.

- **Choose your model.** Use OpenAI, Claude, DeepSeek, Kimi and other providers, or a custom OpenAI-compatible endpoint. See [supported providers](./docs/configuration.md#credentials-and-connection-overrides).
- **Work on your codebase.** Read, search and edit files; run shell commands, builds and tests, and keep servers or long builds running as [background tasks](docs/execution-sessions.md#background-tasks). Delegate investigations to [subagents](docs/execution-sessions.md#subagents) that return only their findings, running in parallel in the background while the TUI shows what each one is doing and lets you open or stop any of them, and message them to follow up or correct course without starting over; background writers get their own git worktree and return their changes as a branch.
- **Guide the agent.** Attach files and screenshots, send corrections while the agent works, queue follow-ups, or stop a run.
- **Resume your work.** Search saved sessions, pick up a previous conversation, or branch from an earlier message. Automatic context compaction supports longer tasks.
- **Extend your workflow.** Connect tools through [MCP](./docs/mcp.md) and reuse task instructions with [Agent Skills](./docs/configuration.md#agent-skills).

## Tools and integrations

| Capability | Setup and documentation |
| --- | --- |
| Web search and fetch | `/web` — provider-native search for supporting models, Exa or DeepSeek search, and public-page fetching; [guide](./docs/web.md) |
| Browser automation | `/browser` — set up agent-browser as the ordinary MCP service `user:browser` on macOS/Linux; [guide](./docs/browser.md) |
| Computer Use | `/desktop` — set up Cua Driver as the ordinary MCP service `user:cua`; [Computer Use](./docs/desktop.md) |
| MCP servers | `/mcp` or `aice mcp` — connect external tools and resources; [guide](./docs/mcp.md) |
| Editors and evaluation harnesses | `aice acp` — serve AICE over the Agent Client Protocol; [guide](./docs/acp.md) |
| Agent Skills | `/skills` — list the startup `SKILL.md` catalog; restart after changing Skills; [guide](./docs/configuration.md#agent-skills) |

AICE runs tools with your local user permissions; the workspace is not an OS
sandbox. Inside the workspace, ordinary reads, writes and commands run without
prompts; access outside it and outbound, destructive or privileged commands ask,
and credential files are denied. `permissions` rules in settings can allow, ask
for or deny specific commands and paths (not MCP or web tools, which have
their own permissions). By default an action classifier decides most of those
prompts (`permission_mode: auto`); `default` asks you instead; see [auto mode](./docs/execution-sessions.md#auto-mode). Model requests send task context to
your configured provider.
See [tool permissions](./docs/execution-sessions.md#tool-execution-boundary)
and [Project Trust](./docs/project-trust.md) before working with sensitive projects.

## Roadmap

The next priorities are keeping a project's intent, code, tests and
documentation consistent as it changes, through change-time checks, milestone
audits and calibrated judgments, followed by authentication and connection
management, reliable everyday use, code quality evaluation and maintenance
workflows. Later
directions include a shared runtime across interfaces, MCP specification
alignment, a cloud agent bot and harness self-improvement.
See the [Roadmap](./ROADMAP.md) for current foundations, priorities and future work.

## Documentation and community

- [Documentation](./docs/README.md): setup, configuration, integrations and architecture.
- [Issues](https://github.com/ch1lam/aice-cli/issues/new/choose): ask questions, report bugs or propose improvements. English and Chinese are welcome.
- [Contributing](./CONTRIBUTING.md): development setup, verification and pull requests.
- [Security](./SECURITY.md) and [Code of Conduct](./CODE_OF_CONDUCT.md): reporting channels and community expectations.
- [Releases](https://github.com/ch1lam/aice-cli/releases): downloads and release notes.

AICE is maintained by [@ch1lam](https://github.com/ch1lam) and is under active
development. Session and configuration formats may change before a stable release.

## License

[Apache-2.0](./LICENSE).
