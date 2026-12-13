# Maintaining AICE

Start with [AGENTS.md](../AGENTS.md) for task routing and
[Architecture](architecture.md#design-philosophy) for the design philosophy.
This guide connects those rules to code and records unresolved discrepancies;
it does not define a second set of product behavior.

## Trace a change

Choose the affected path, then read its implementation, callers, and relevant
tests. Search for the named symbols rather than relying on line numbers.

| Path | Entry points | Existing verification starting points |
| --- | --- | --- |
| Startup and composition | [app.go](../internal/app/app.go): `NewCommand`, `newRunEnvironment`, `Interactive`, `Print`, `frontend`, `sessionTools`/`sessionLoop`; [run_scope.go](../internal/app/run_scope.go): per-run bindings shared by Print and interactive runs | [app_test.go](../internal/app/app_test.go), [app_tools_test.go](../internal/app/app_tools_test.go) |
| Model/tool loop | [loop.go](../internal/agent/loop.go), [tools.go](../internal/agent/tools.go), [finalize.go](../internal/agent/finalize.go) | [loop_test.go](../internal/agent/loop_test.go), [retry_test.go](../internal/agent/retry_test.go) |
| Subagents | [tool/agent.go](../internal/tool/agent.go) (tool contract and result), [app/subagent.go](../internal/app/subagent.go) (child Loop, Session, explore Guard, classifier transcript, background start), [app/subagent_model.go](../internal/app/subagent_model.go) (`subagent_model`/`subagent_thinking` resolution), [app/subagent_fork.go](../internal/app/subagent_fork.go) (fork history, prompt and tool definitions; `agent.RequestHistory` in [agent/tools.go](../internal/agent/tools.go)), [app/subagent_messages.go](../internal/app/subagent_messages.go) and [tool/send_message.go](../internal/tool/send_message.go) (background child state, turns, `send_message` steering and continuation through `Tasks.Continue`), [app/write_claims.go](../internal/app/write_claims.go) (file claims of concurrent writers), [app/worktree.go](../internal/app/worktree.go) (worktree checkout, commit and Guard); bound per main run in `Print` and `interactiveRun.Run`; background children run as `StartRun` tasks in [tool/tasks.go](../internal/tool/tasks.go); their completions become notifications in [tool/task_tools.go](../internal/tool/task_tools.go) (`TakeNotice`), taken and awaited through `taskNotifications`/`awaitSubagents` in [app/builtin_tools.go](../internal/app/builtin_tools.go); an idle TUI wakes through `AwaitCompletion` and a `Notification` run ([tui/background_tasks.go](../internal/tui/background_tasks.go), [app/interactive_run.go](../internal/app/interactive_run.go)); child runs reach the TUI as `interaction.AgentUpdate`s ([app/agent_updates.go](../internal/app/agent_updates.go) `followChild`, [tui/agents.go](../internal/tui/agents.go)); the panel below the composer lists shell tasks and subagents ([tui/panel_view.go](../internal/tui/panel_view.go), [tui/input_panel_actions.go](../internal/tui/input_panel_actions.go)) from `interaction.BackgroundTasks` and agent updates | [app/subagent_test.go](../internal/app/subagent_test.go), [app/subagent_messages_test.go](../internal/app/subagent_messages_test.go), [app/subagent_fork_test.go](../internal/app/subagent_fork_test.go), [tool/agent_test.go](../internal/tool/agent_test.go), [tool/tasks_run_test.go](../internal/tool/tasks_run_test.go), [tool/tasks_test.go](../internal/tool/tasks_test.go), [app/worktree_test.go](../internal/app/worktree_test.go), [app/write_claims_test.go](../internal/app/write_claims_test.go), [app/subagent_model_test.go](../internal/app/subagent_model_test.go), [app/background_tasks_test.go](../internal/app/background_tasks_test.go), [app/notifications_test.go](../internal/app/notifications_test.go), [agent/notifications_test.go](../internal/agent/notifications_test.go), [app/agent_updates_test.go](../internal/app/agent_updates_test.go), [tui/agents_test.go](../internal/tui/agents_test.go) |
| Steering and follow-up | [interactive_run.go](../internal/app/interactive_run.go), [mailbox.go](../internal/interaction/mailbox.go) | [interactive_run_test.go](../internal/app/interactive_run_test.go), [mailbox_test.go](../internal/interaction/mailbox_test.go) |
| Durable history and compaction | [app/conversation.go](../internal/app/conversation.go), [app/session.go](../internal/app/session.go), [app/compact.go](../internal/app/compact.go), [session/store.go](../internal/session/store.go), [session/replay.go](../internal/session/replay.go) | [store_test.go](../internal/session/store_test.go), [app/compact_test.go](../internal/app/compact_test.go), [long_task_test.go](../internal/app/long_task_test.go) |
| Project history picker, titles and restoration | [app/session_browser.go](../internal/app/session_browser.go), [app/session_title.go](../internal/app/session_title.go) (generated titles, started from `interactiveRun.Run`), [app/session_rename.go](../internal/app/session_rename.go), [app/session_resume.go](../internal/app/session_resume.go), [app/session_transcript.go](../internal/app/session_transcript.go), [tui/session_picker.go](../internal/tui/session_picker.go), [session/read.go](../internal/session/read.go) | [app/session_browser_test.go](../internal/app/session_browser_test.go), [app/session_title_test.go](../internal/app/session_title_test.go), [app/session_transcript_test.go](../internal/app/session_transcript_test.go), [tui/session_picker_test.go](../internal/tui/session_picker_test.go), [session/read_test.go](../internal/session/read_test.go) |
| Auto mode routing and classifier | [auto_mode.go](../internal/app/auto_mode.go), [classifier_model.go](../internal/app/classifier_model.go), [classify](../internal/classify) | [auto_mode_test.go](../internal/app/auto_mode_test.go), [classify_test.go](../internal/classify/classify_test.go), [classifier_eval_integration_test.go](../internal/app/classifier_eval_integration_test.go) |
| Permission checks and replies | [guard_bridge.go](../internal/app/guard_bridge.go), [guard.go](../internal/guard/guard.go), [command.go](../internal/guard/command.go) | [app_guard_test.go](../internal/app/app_guard_test.go), [guard_test.go](../internal/guard/guard_test.go) |
| Trust, prompts, Skills | [project_trust.go](../internal/app/project_trust.go), [project_prompt.go](../internal/app/project_prompt.go), [skills.go](../internal/app/skills.go), [skill/discover.go](../internal/skill/discover.go) | [project_prompt_test.go](../internal/app/project_prompt_test.go), [skills_test.go](../internal/app/skills_test.go), [resource_test.go](../internal/trust/resource_test.go) |
| Settings and Usage | [config/settings_schema.go](../internal/config/settings_schema.go), [config/settings_patch.go](../internal/config/settings_patch.go), [app/settings_apply.go](../internal/app/settings_apply.go), [app/settings_lifecycle.go](../internal/app/settings_lifecycle.go), [app/usage.go](../internal/app/usage.go), [tui/settings_panel.go](../internal/tui/settings_panel.go); see [lifecycle contracts](contracts.md#settings-and-usage-capabilities) | [app/settings_test.go](../internal/app/settings_test.go), [app/settings_tui_test.go](../internal/app/settings_tui_test.go), [config/settings_patch_test.go](../internal/config/settings_patch_test.go), [tui/settings_panel_test.go](../internal/tui/settings_panel_test.go), [app/usage_test.go](../internal/app/usage_test.go) |
| Interactive commands and `/new` | [interactive_commands.go](../internal/app/interactive_commands.go), [tui/command.go](../internal/tui/command.go), [tui/command_flow.go](../internal/tui/command_flow.go) | [interactive_commands_test.go](../internal/app/interactive_commands_test.go), [command_test.go](../internal/tui/command_test.go), [command_flow_test.go](../internal/tui/command_flow_test.go) |
| Transcript folds and mouse input | [tui/fold.go](../internal/tui/fold.go), [tui/fold_mouse.go](../internal/tui/fold_mouse.go), [tui/transcript_viewport.go](../internal/tui/transcript_viewport.go), [app/display_output.go](../internal/app/display_output.go) | [fold_test.go](../internal/tui/fold_test.go), [fold_mouse_test.go](../internal/tui/fold_mouse_test.go), [display_output_test.go](../internal/app/display_output_test.go) |
| Side conversations | [app/side_thread.go](../internal/app/side_thread.go), [tui/side_thread.go](../internal/tui/side_thread.go) | [side_thread_lifecycle_test.go](../internal/app/side_thread_lifecycle_test.go), [tui/side_thread_test.go](../internal/tui/side_thread_test.go) |
| Provider and protocol changes | [providers.go](../internal/app/providers.go), [provider](../internal/provider), [api](../internal/api) | Cross-provider table tests in [provider_test.go](../internal/provider/provider_test.go), cross-adapter table tests in [adapters_test.go](../internal/apitest/adapters_test.go), the affected provider and adapter tests; shared fixtures in [apitest](../internal/apitest) |
| Browser preset | [browser/preset.go](../internal/browser/preset.go), [app/browser.go](../internal/app/browser.go), [deps/agentbrowser.go](../internal/deps/agentbrowser.go) | [browser/preset_test.go](../internal/browser/preset_test.go), [app/management_actions_test.go](../internal/app/management_actions_test.go) |
| Web search and fetch | [app/web.go](../internal/app/web.go) (`bindWeb`), [app/web_commands.go](../internal/app/web_commands.go), [config/web.go](../internal/config/web.go), [web/resolve.go](../internal/web/resolve.go), [web/exa/client.go](../internal/web/exa/client.go), [web/deepseek/client.go](../internal/web/deepseek/client.go), native search: [llm/web_search.go](../internal/llm/web_search.go), [openairesponses/web_search.go](../internal/api/openairesponses/web_search.go), [anthropic/web_search.go](../internal/api/anthropic/web_search.go), [web/httpfetch/fetch.go](../internal/web/httpfetch/fetch.go), [guard/network.go](../internal/guard/network.go), [tool/web_search.go](../internal/tool/web_search.go), [tool/web_fetch.go](../internal/tool/web_fetch.go) | [app/web_test.go](../internal/app/web_test.go), [app/web_commands_test.go](../internal/app/web_commands_test.go), [config/web_test.go](../internal/config/web_test.go), [web/web_test.go](../internal/web/web_test.go), [exa_test.go](../internal/web/exa/exa_test.go), [deepseek_test.go](../internal/web/deepseek/deepseek_test.go), [llm/web_search_test.go](../internal/llm/web_search_test.go), [agent/web_search_test.go](../internal/agent/web_search_test.go), [openairesponses/web_search_test.go](../internal/api/openairesponses/web_search_test.go), [anthropic/web_search_test.go](../internal/api/anthropic/web_search_test.go), [fetch_test.go](../internal/web/httpfetch/fetch_test.go), [guard/network_test.go](../internal/guard/network_test.go) |
| MCP transport and run catalog | [mcpclient/client.go](../internal/mcpclient/client.go), [app/mcp_owner.go](../internal/app/mcp_owner.go), [app/mcp_catalog.go](../internal/app/mcp_catalog.go), [agent/tool_selection.go](../internal/agent/tool_selection.go) | [mcpclient/lifecycle_test.go](../internal/mcpclient/lifecycle_test.go), [app/mcp_startup_test.go](../internal/app/mcp_startup_test.go), [app/mcp_loop_test.go](../internal/app/mcp_loop_test.go), [agent/tool_selection_test.go](../internal/agent/tool_selection_test.go) |
| MCP management, authorization and OAuth | [app/mcp_management.go](../internal/app/mcp_management.go), [app/mcp_guard.go](../internal/app/mcp_guard.go), [config/mcp_permissions.go](../internal/config/mcp_permissions.go), [mcpauth](../internal/mcpauth) | [app/mcp_tui_test.go](../internal/app/mcp_tui_test.go), [app/mcp_permissions_test.go](../internal/app/mcp_permissions_test.go), [app/mcp_oauth_login_test.go](../internal/app/mcp_oauth_login_test.go), [app/mcp_oauth_refresh_test.go](../internal/app/mcp_oauth_refresh_test.go) |
| Computer Use preset and MCP evaluation | [app/desktop.go](../internal/app/desktop.go), [desktop/preset.go](../internal/desktop/preset.go), [lexical retrieval tests](../internal/app/mcp_search_test.go) | [desktop/preset_test.go](../internal/desktop/preset_test.go), [app/settings_tui_test.go](../internal/app/settings_tui_test.go) |
| Print and ACP integrations | [json_printer.go](../internal/app/json_printer.go), [app/acp.go](../internal/app/acp.go), [acp](../internal/acp), [Harbor agent](../evals/harbor/aice_acp.py) | [stream_printer_test.go](../internal/app/stream_printer_test.go), [app/acp_test.go](../internal/app/acp_test.go), [Evaluation](evaluation.md) |
| Evaluation experiments | [session/stats.go](../internal/session/stats.go), [app/session_stats.go](../internal/app/session_stats.go), [compare.py](../evals/harbor/compare.py), [replay runner](../internal/app/replay_eval_integration_test.go), [maintenance tasks](../evals/tasks) | [stats_test.go](../internal/session/stats_test.go), [test_compare.py](../evals/harbor/test_compare.py), [replay_eval_test.go](../internal/app/replay_eval_test.go), [test_tasks.py](../evals/tasks/test_tasks.py), [Evaluation](evaluation.md) |

For a new feature, identify what state it adds, who owns that state, how it
ends, and whether it is durable. Prefer an ordinary tool, application command,
provider adapter, or UI change when that boundary is sufficient. Changes to
Loop control flow or persistence need a specific reason and boundary tests;
adding a framework is not a substitute for identifying the owner.

### Follow one interactive request

`prepareRunEnvironment` assembles the workspace, startup instructions, tools
and Guard after model/Trust loading. `Interactive` owns their process lifetime
and closes the conversation's current Store after the frontend stops. Provider
changes rebuild the Loop; ordinary model selection reuses it unless recovering
an unavailable model. Both retain the Session Guard. `/new` detaches the Store
and, like a Session switch, clears BTW threads and transient grants.

`NewRun` creates an input mailbox and lazily starts storage. `beginMainRun`
freezes settings and registers one transcript owner. The Loop accepts inputs,
records ended assistants before tools, and records results before later effects.
`conversationState.recordMessage` serializes durable appends and publishes only
paired history; side questions copy that view under its short read lock. Model
streaming and filesystem I/O do not run while that read lock is held.

The frontend controller creates the cancellation context and owns its update
channel. Cancellation reaches the Loop, providers and tools; the message recorder
has a bounded cleanup deadline for known results. `endMainRun` removes transient
ownership, the mailbox seals, and the controller closes the update channel.
Frontend shutdown cancels and waits for its controllers before application
storage closes. See [Runtime contracts](contracts.md#concurrency-and-tui).

These boundaries provide concrete maintenance checks: an authorization lifetime
change belongs to Session/Guard wiring, Bash output changes stay in the tool,
and a Session record change reaches storage, app coordination and consumers
without requiring provider SDK changes. Avoid splitting these owners merely to
reduce file size; extract a new boundary when a real change needs it.

### Main-path acceptance

Use the following cross-boundary tests when changing the main TUI/Print path.
Their presence is a verification map, not a claim that they passed on this host.

| Boundary | Representative tests |
| --- | --- |
| Attachment admission and immutable input | [file_input_test.go](../internal/app/file_input_test.go) |
| Prepared-run revisions and settings exclusion | [settings_test.go](../internal/app/settings_test.go) |
| Steering, follow-up and terminal sealing | [mailbox_test.go](../internal/interaction/mailbox_test.go), [interactive_run_test.go](../internal/app/interactive_run_test.go) |
| Complete tool calls and Guard checks | [stream_failure_test.go](../internal/agent/stream_failure_test.go), [guard_scopes_test.go](../internal/app/guard_scopes_test.go) |
| Record-before-effect and cancellation recovery | [persistence_boundary_test.go](../internal/app/persistence_boundary_test.go), [mutation_persistence_test.go](../internal/app/mutation_persistence_test.go) |
| Long runs and compaction failures | [long_task_test.go](../internal/app/long_task_test.go) |
| Frontend shutdown and current-resource cleanup | [run_test.go](../internal/tui/run_test.go), [web_lifecycle_test.go](../internal/app/web_lifecycle_test.go), [session_test.go](../internal/app/session_test.go) |

Print has ephemeral history unless a Session is requested; interactive execution
owns durable conversation publication and concurrent side snapshots. Preserve
these differences. Lifecycle admission, transcript ownership and TUI delivery
previews also have different authority and must not be merged merely to reduce
state. GUI, remote transport and simultaneous frontend control are not implemented.

Domain guides own their verification scope and live-service or platform gaps:
[MCP](mcp.md#verification-evidence), [Computer Use](desktop.md#verification),
[Browser](browser.md#verification) and [Web](web.md#exa-adapter). Commands to
reproduce them are in [Verification and collaboration](collaboration.md). Do not
infer live-service, real-model or cross-platform acceptance from local tests.

## Resolving discrepancies

Code proves current behavior, tests prove the cases they cover, and an owning
document states the intended contract. None alone proves that a conflicting
piece is correct. Use this procedure:

1. Describe the trigger, observed behavior, intended behavior, and affected
   boundary. Read the complete call path before assigning the discrepancy.
2. Check callers, tests, and focused git history for the reason behind it.
   A comment, passing test, or newer timestamp alone is not a design decision.
3. If the implementation clearly matches an accepted change, correct stale
   documentation and comments. If the intended contract is clear and the code
   violates it, record or fix a regression with a focused test. Do not weaken
   the contract just to describe the bug as normal behavior.
4. Ask the user when the evidence leaves multiple product choices, especially
   permission lifetime, persistence, compatibility, or feature scope. Continue
   independent work while that decision is pending.
5. Update the owning document and cross-links together. For unresolved work,
   record the evidence, decision status, and acceptance conditions here; remove
   the entry once the fix and durable documentation land. Do not retain a
   growing archive of completed implementation plans.

Keep user guides about observable behavior, architecture about ownership and
tradeoffs, contracts about runtime guarantees, and local comments about intent
that cannot be understood from the code alone. Internal enum lists, private
field names, provider counts, and build commands are easy to duplicate and
forget; link to their owner when a copy adds no user value.

## Documentation upkeep

Describe the current design directly, including its rationale, ownership and
limits. Remove superseded alternatives, transition instructions, completed plans
and dated verification narratives when the final design is in place. Git history
retains implementation history; maintained guides are not a change journal.
Keep reproducible verification commands and evaluation task specifications.
Session recovery and supported-format rejection are current behavior, not
historical documentation.

When a change alters behavior, search the repository for text that describes
it, such as other guides, code comments, user-facing strings and test comments,
and correct that text in the same change. Check new text against the code it
describes before committing it; a change can also write wrong text itself.
Prefer a [documentation check](collaboration.md#documentation-checks) to a
second hand-maintained copy of a value, and delete text that only restates
code. The built-in `check-change` Skill does this search for a diff, commit or
branch with an independent read-only subagent and reports each finding with
code evidence; its accuracy is measured by the
[change-check cases](evaluation.md#change-check-cases).

State the actor explicitly, put a condition before its action, and give each
instruction one main operation. Use Process, Session and Agent run consistently;
see [configuration lifetimes](configuration.md#configuration-lifetimes). Apply
these clarity rules to Chinese prose without English word-count rules or a claim
of STE compliance. Clear wording does not verify implementation behavior.

[Verification](collaboration.md#documentation-checks) owns the checks that
compare documented CLI flags and run limits with the code. They cover only
those facts; behavior still needs its owning tests and the discrepancy
procedure above.

## Known discrepancies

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
