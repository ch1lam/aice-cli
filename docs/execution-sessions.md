# Tool Execution and Sessions

## Run resource limits

AICE has no model-round or tool-step ceiling by default. Optional
`--run-token-budget N` and `--run-timeout 30m` bound one Agent run. They work in
interactive and print modes, with the same configuration precedence as model
settings. Defaults, settings keys and environment variables for every run limit
are in the [run limits table](configuration.md#run-limits).

A run includes its steering and queued follow-up inputs. Automatic compaction
is charged to the same run. A new user-triggered run starts a fresh budget,
including when continuing an existing Session; historical usage is not charged
again. These are run controls, not a persistent Session or Goal budget. A
[subagent's](#subagents) usage counts toward the run whose message reports it,
and the wait for background subagents that ends a run is part of that run,
so its timeout bounds the wait.

Token accounting uses provider-reported total tokens, including cached tokens;
when total is absent it sums normalized input, output, cache-read and cache-write
counts without counting reasoning twice. Reported failed attempts count too.
Missing usage is not estimated, so providers that omit it cannot be fully bounded
by tokens; use a timeout as well. Checks occur before model requests and tools,
not while individual tokens stream. A response or in-flight compaction operation
can overshoot the budget. This is not an exact billing cap. A final answer that
already completed without tools remains successful.

Timeouts include model requests, retries, tools, approval waits and compaction.
Providers and tools must observe context cancellation; cleanup may take additional
time. A caller's earlier deadline or cancellation keeps its original meaning.

On exhaustion the Loop stops new work, records known outcomes and paired error
results for skipped calls, then records the stop reason without another model
request. Print mode exits nonzero for a resource stop; interactive mode returns
control to the user. Completed edits are retained. Send a new message to continue
with a fresh run budget, or restart with different limits. This does not bypass
Guard or Project Trust.

### Optional turn limit

`--max-turns N` optionally bounds model request attempts in each Agent run.
`0` is unlimited; positive integers set a ceiling. Each call to the
model counts once, including failed attempts and retries. Tool calls do not count
separately, and a synthetic terminal message does not consume another turn.

The last permitted model response's valid tool batch executes normally through
Guard, subject to token/time budgets and cancellation. If continuation would
require another model request, the Loop records `maximum model turns reached`
and stops without requesting a final summary. A final answer at the limit still
succeeds if no steering or follow-up needs another model request. Print mode
exits nonzero for a limit stop; interactive mode returns control to the user.
Completed actions and accepted inputs remain in history.

Steering and queued follow-ups share the count; a new run starts fresh. Automatic
compaction does not reset it. Summary generation uses separate loops with their
own turn counters; it does not consume the main run's turn allowance. No new
compaction starts once the main turn limit has been reached. Use token/time
budgets as well to bound resources across compaction and the main run.

### Repeated-tool detection

AICE stops after `--run-no-progress-limit N` consecutive completed tool rounds
have identical ordered tool names, arguments and results; `N >= 2`, or `0`
disables it. The default threshold is in the
[run limits table](configuration.md#run-limits). JSON object key order and whitespace do not
matter; different call IDs, timestamps or assistant commentary alone do not
count as progress. Result content, error status, diff, truncation and structured outcome details
participate in the comparison. Web evidence metadata does not, nor does an
auto-mode review: its reason and usage, and the text of a call it refused, vary
between identical calls. Repeated denials are detected too.

Changed tool work resets the streak. Accepted steering and natural completion
also reset it, so queued follow-ups and new runs start fresh. Compaction does
not reset it. This counter is separate from the resource budget, which remains
shared across steering and follow-ups in the same run.

Detection happens after the whole tool round completes: actual outcomes are
retained, then a terminal reason is recorded without another model request.
Print mode exits nonzero; interactive mode returns control to the user. Review
the results and adjust the instruction or threshold before continuing. No work
is rolled back, and this stop is not automatically retried.

This is a conservative repetition heuristic, not a semantic progress evaluator.
Alternating cycles and commands whose output keeps changing can escape it;
legitimate polling that repeatedly returns the same result can trigger it.
For polling tasks, adjust or disable detection and consider a timeout. The
check does not impose a maximum on productive model rounds or tool calls.

## Tool execution boundary

Built-in tools run with the filesystem, process, network, environment, and
credential permissions of the AICE process. Every tool call is checked inline
by the intrinsic execution gate (`internal/guard`) before it runs.
`agent.NewLoop` requires a non-nil `Guard` when the tool set is non-empty
(compaction loops may omit both). Unknown tool names return Decision `ask`
(`RuleID` `unknownTool`); non-interactive runs treat `ask` as `deny`
unless `--yolo` is set.
The `skill` tool is a known tool: it has no path argument and returns
content already parsed at startup, so Check allows it after the known-tool
gate. File policies and path access do not apply to it.
`tool_result_read` is a known tool that reads retained tool results on the
active ancestry (see [MCP readback](mcp.md#model-views-and-result-readback));
Check allows it without path policy.
`task_output` and `task_kill` are known tools that act only on
[background tasks](#background-tasks) this process started for the current
Session: commands the gate already checked and subagents whose every call it
checks; Check allows them. `agent` and `send_message` are known tools Check
allows for the same reason: a [subagent](#subagents) only works through its
own Guard. `request_user_input` is known and allowed, since it only asks the
person.
`tool_search`, `mcp_resource_list` and `mcp_server_info` are known discovery tools.
Their application catalog uses only explicitly supplied service bindings and
checks current eligibility. The lazy connection owner requires a separate saved
connection approval or ordinary yolo Ask bypass before connecting. Discovery and
reading initialization instructions grant no execution rights; selected MCP
tools and resource readers still cross the identity-bound Guard. Server text is
source-tagged untrusted data, never a policy update. CLI and interactive management
publish connection changes and revocation; see
[MCP](mcp.md#run-catalog-and-tool-search).
`web_search` and `web_fetch` are known tools that pass through the same
execution gate without a web confirmation step: `web_search` allows when a
search service is bound (instance ID plus endpoint origin, set by the
application per run; without a binding it denies) and `web_fetch` allows
when the URL passes the shared URL-shape check (malformed URLs, userinfo,
zone-scoped IPv6 and non-default ports deny). Address validation, redirects
and body limits run inside the tool, outside the Guard lock. See [Web search
and fetch](web.md#permissions).
Provider-hosted web search is the one network access that bypasses this gate:
it is not a tool call but part of the model response, so no Guard check,
permission rule or auto-mode review sees it, and the classifier never sees its
queries or results. It is enabled only when `native` is the first usable entry
in `web.search.priority` (the default) and the model supports it; see [native
search](web.md#native-search).
[Computer Use](desktop.md) is the ordinary MCP service `user:cua`; its tools
use the same identity-bound MCP Guard and ask like any other service's.
Workspace file policies do not constrain GUI actions in other applications.
Removed `desktop_*` names follow ordinary unknown-tool policy.
`request_user_input` is a known interactive-only tool: the gate allows it
without an extra confirmation step, and answers never change the
authorization scope (`--yolo` never answers for the user). The tool is
registered only for interactive runs; `--print`, Harbor, and `/btw` never
see its schema, so a model without a frontend states the missing
information in its output instead of waiting. Answers travel on a dedicated
reply channel, never the steering mailbox, and each prompt accepts exactly
one submission bound to its tool-call ID: skips stay skips, late or
duplicate replies are dropped, and cancellation wins over a racing submit.
`--workspace` sets the default working directory and is the boundary used by
the path-access gate; it is not a sandbox.

[Browser automation](browser.md) is the ordinary MCP service `user:browser`; its
tools ask through the same MCP Guard and do not add website action or domain
isolation; see [Browser automation](browser.md#screenshots-and-authority).

This section is the source of truth for Guard product behavior. Other
documents should link here instead of restating these lists.

### Policies

`internal/app` constructs the gate through `newExecutionGuard` and
`executionGuardConfig`, passing the physical workspace, the workspace as
spelled as `BashDirectory` (where the bash tool starts, keeping a symlinked
`$PWD`), discovered skill directories as `ReadOnlyRoots`, AICE credential
stores, AICE control files and the [permission rules](#permission-rules)
from settings. The built-in
policies below are fixed in `internal/guard`.

The default permission mode works like accept-edits inside the workspace:
ordinary reads, writes and commands there run without confirmation. The gate
asks when a call leaves the workspace or has a consequence listed below, and
denies credential access.

| Area | Inside the workspace | Outside the workspace |
| --- | --- | --- |
| Read (`read`/`grep`/`find`/`ls`, bash read commands, `<`) | allow | ask `path.outside.read`; `ReadOnlyRoots` allow |
| Write (`write`/`edit`, bash write commands, every output redirect including `2>` and `&>`) | allow | ask `path.outside.write` |
| Recursive delete (`rm -r`, `find -delete`) of concrete paths | allow | ask `path.outside.write` and `bash.delete` |
| `/dev/null`, `/dev/zero`, `/dev/random`, `/dev/urandom`, `/dev/std{in,out,err}`, `/dev/tty`, `/dev/fd/N` | allow | allow |

Bash commands are parsed with `mvdan.cc/sh`. Launchers (`env`, `time`, `nice`,
`nohup`, `command`, `builtin`, `exec`, `timeout`, `stdbuf`, `xargs`, `sudo`, `doas`,
`pkexec`, `run0`), `bash`/`sh`/`zsh`/`dash`/`ksh -c` scripts and `find -exec`
commands are unwrapped and checked as the command they run. A command table
records which operands are patterns or messages rather than paths (`grep`,
`rg`, `sed`, `awk`, `jq`, `echo`, `printf`, ...), which are read and which are
written (`cp`/`mv` destinations, `curl -o`, `sed -i`, `go build -o`, ...). Files a `sed` script names are read (`r`, `R`, `-f`) or written (`w`, `W`, `s///w`), and a computed `sed` script asks `bash.dynamic`; git `--git-dir`/`--work-tree` are accessed like `-C`, and `--output`, `--output-directory` and `format-patch -o` are written.
Commands outside the table treat path-like operands (with `/`, `~`, a dotted name, `.` or `..`) as writes; `docker`/`podman`
bind-mount sources (`-v SRC:DST`, `--mount source=SRC`) are writes. Unquoted
backslash escapes are removed (`\rm` is `rm`). `$HOME`, `$TMPDIR` and literal
assignments earlier in the same command line (`X=~/.ssh`, `export`,
`declare`, `local`, `readonly`, `X+=`) are substituted, and so are literal
`for` items, `set --` operands and function call arguments (`$1`, ...); other
expansions are unresolved. A variable the command line sets any other way (a
command substitution or other unresolved expansion, an array, `read`,
`mapfile`, `getopts`, `printf -v`, `shift`) is computed: a path that expands it
asks `bash.dynamic`. A variable that `if`/`case` branches, `&&`/`||` or loops
may leave with different values keeps all of them, and a command is checked
once for each; more than 64 combinations, or a loop whose values keep
changing, asks `bash.dynamic`. `for` loop items are checked as reads. A
literal `eval` script is checked like `bash -c`.

Relative paths follow the working directory as bash does, starting from
`BashDirectory`. `cd`/`pushd` move it logically (`cd link/..` returns to where
it started, and `cd ..` leaves a symlinked workspace for the link's parent), while a relative path
resolves from the physical directory, and a target with `..` is also checked
as `cd -P` resolves it. A statement that may fail keeps the directory it
started in as a candidate: `cd dir; cat f` checks `f` in both directories,
`cd dir && cat f` only in `dir`. Subshells, pipelines, command and process
substitutions, background jobs and `bash -c` scripts restore the directory.
`command cd`, `builtin cd`, literal `eval` scripts and calls of functions
defined earlier in the command line change it; a function body is checked
where it is defined and from each caller's directory, and a loop whose body
changes directory is checked again from an unknown one. The directory becomes
unknown after `cd -`, `popd`, `source`, an expansion, a target that is not an
existing directory, `~user`, a bare name while `CDPATH` may be set,
`env -C`/`--chdir` and `find -execdir`; every relative path from an unknown
directory asks `bash.dynamic`. A `trap` action may run at any later point, so
it is checked after the command line with its final functions, from an unknown
directory and with every variable the command line sets computed (so
`tmp=$(mktemp); trap 'rm -f "$tmp"' EXIT` asks); a computed action asks
`bash.dynamic`.

Boundary checks use physical paths: symlinks in the longest existing prefix
are resolved for every file action, bash included, so a workspace symlink to
`~/.ssh` is a credential and one to another directory is outside access,
shown and granted by its target. A dangling symlink resolves by its target
too, so the check does not depend on whether the target exists yet. Grants, read-only roots and rule paths are
stored physically as well.

The table is a usability boundary, not isolation. Inline programs
(`python -c`, `node -e`), scripts written and then run, build tools (`make`,
`npx`) and requests that carry data in a URL run like any other workspace
command; only an OS sandbox can contain them.

Command consequences ask with one combined approval named after the most
severe rule:

| Rule | Commands |
| --- | --- |
| `bash.privileged` | `sudo`, `su`, `doas`, `pkexec`, `run0`, `docker`/`podman` `run`/`create --privileged` |
| `bash.disk` | `dd of=/dev/...`, `mkfs*`, `wipefs`, `blkdiscard`, `fdisk`/`sfdisk`/`cfdisk`, `parted`/`sgdisk`, `diskutil erase*`/`partition*` |
| `bash.fetchExec` | downloaded content piped or substituted into a shell or interpreter, such as `curl URL \| sh` or `bash <(curl URL)` |
| `bash.dynamic` | a command name from a variable or substitution (`$CMD push`), `eval`, `bash -c`, `trap` or `sed` of a computed script, scripts or functions nested too deeply to inspect, a relative path from an unknown working directory or a computed variable, variables with too many possible values or that a loop keeps changing, git aliases (`git config alias.*`, `git -c alias.*`) |
| `bash.permissions` | `chmod -R 777` and equivalents, `chown -R`, `chgrp -R` |
| `bash.delete` | `shred`; a recursive delete whose target is unresolved, a glob at the workspace root, the workspace itself, `.git` or below, outside the workspace, or supplied by `xargs`/`find -exec`; `find -delete` at the workspace root without a test such as `-name` |
| `bash.loseWork` | `git reset --hard`, `git clean -f`, `git checkout .`/`git restore .`, `git stash drop`/`clear`, `git branch -D` |
| `bash.outbound` | `git push`; `curl` request bodies or uploads (`-d`, `-F`, `-T`, `--data*`, `--json`, non-GET `-X`); `wget --post-*`/`--body-*`/non-GET `--method`; `ssh`, `scp`, `sftp`, `nc`, `telnet`, `socat`, `ftp`; remote `rsync`; package publishing; `docker`/`podman push`; mutating `gh` subcommands and `gh api` writes |

Two denylists apply to `read`/`write`/`edit`/`bash`/`grep`/`find`/`ls`:

- **Secret files** — rule `secret-files` denies existing files with the
  basenames `.env`, `.env.local`, `.env.production`, `.env.prod` and
  `.dev.vars`. Template names `*.example.env`, `*.sample.env`, `*.test.env`,
  `.env.example`, `.env.sample` and `.env.test` are allowed. There is no
  `.env.*` glob. Unresolved expansions are denied conservatively. The `skill`
  tool has no path argument.
- **Credentials** — rule `credentials` denies every operation, whether or not
  the target exists and including a glob that could match one, on `~/.ssh/` (except `*.pub`, `known_hosts`,
  `known_hosts.old` and `config` directly inside it), `~/.aws/`, `~/.gnupg/`,
  `~/Library/Keychains/`, `~/.netrc`, `~/.git-credentials`, `~/.npmrc`,
  `~/.pypirc`, `~/.docker/config.json`, `~/.kube/config`,
  `~/.config/gh/hosts.yml`, and AICE's `auth.json`,
  `claude-subscription-auth.json` and `codex-auth.json`.

**Control files** — rule `controlFile.write` asks for every write to
`~/.aice/settings.json`, `~/.aice/trust.json` and the workspace's
`.aice/settings.json`, `.aice/SYSTEM.md`, `.aice/APPEND_SYSTEM.md` and
`.mcp.json`, and for every bash invocation of the AICE binary (`aice` or `aice.exe`, or
`go run ./cmd/aice`) except `--version`/`-v`, `--help`/`-h` before any `--`, `help`,
`mcp status [name]` and `session tree` (whose `--workspace` and `--session`
operands still get the ordinary workspace-boundary check): its subcommands approve MCP connections, save permissions and
credentials, or start another agent. Path grants, exact command grants and
allow rules never cover it, so the model cannot change AICE's own
configuration without a confirmation. Reading the files is ordinary access.

Each check returns Decision `allow` / `ask` / `deny`. Non-interactive
`--print` runs treat `ask` as `deny` (fail-closed) unless `--yolo` is
set. `--yolo` upgrades every `ask` to `allow` and skips the interactive
confirmation prompt, except `controlFile.write`: changing AICE's own
configuration could remove a user deny, so it still prompts interactively and
denies under `--print`. It does not lift `deny`: `secret-files`,
`credentials` and `rule.deny` denials are unchanged. Interactive `ask` prompts generate options
from the triggering rule. Grants last for the current Session, across its Agent
runs and provider or credential changes. `/new` clears all dynamic grants,
including when no Session file has been created yet. Policies, skill read
roots, permission rules and the invocation's `--yolo` setting remain unchanged.
Session grants never persist to disk, so resuming a Session in another process
starts without them; an "Always allow" choice saves a permission rule instead.

The gate checks all applicable policies and extracted paths before returning
an approval list. Any hard denial wins before a prompt is shown. When one call
needs command approval and access to several outside paths, every independent
scope must be approved before the tool executes. Repeated normalized paths
appear once per operation. A directory grant may still leave another
already-listed path to confirm for that call; it applies automatically to later
calls. Allow once approves only the displayed scope for that call and creates
no Session grant. Unknown decisions, empty approval lists on `ask`, invalid
replies, and canceled approval waits fail closed.

| Rule | Options |
| --- | --- |
| `path.outside.read` | Allow once; Allow reading this file for this session; Allow reading directory `<dir>/` for this session; Always allow reading directory `<dir>/`; Deny |
| `path.outside.write` | Allow once; Allow writing this file for this session; Allow writing directory `<dir>/` for this session; Always allow writing directory `<dir>/`; Deny |
| `bash.*` | Allow once; Allow this exact command for this session; Always allow `` `<prefix> …` `` commands (`bash.outbound` and `bash.loseWork` only, when one prefix covers every finding); Deny |
| `rule.ask` | Allow once; Allow this exact command for this session (commands only); Deny |
| `unknownTool` | Allow once; Allow tool `"X"` for this session; Deny |
| `mcp.tool` (bound integration) | Allow once; Allow this MCP tool version for this session; Allow this service's current tool versions for this session; Deny |
| `controlFile.write` and other `ask` rules | Allow once; Deny |

The directory options are omitted when the parent is `/` or `$HOME`.

Grant scope within the current Session:

- **file** — that absolute path only; a write grant also covers reads
- **directory** — the parent directory and its descendants; a write grant also
  covers reads
- **exact command** — the identical bash command string
- **tool name** — that unknown tool name (`AllowToolSession`)
- **bound MCP tool/service** — source, service, connection, effective permission
  scope and current tool schema versions; generic name grants do not apply.
  The catalog, Guard and approval bridge enforce this boundary in main runs.
  Connection approval grants no tool permissions. Explicit cross-Session user
  rules are saved separately through MCP management, bound to the reviewed
  connection, configured scope, operation and schema; Session prompts never save
  them. User denies survive yolo. See [MCP permission](mcp.md#bound-execution-permission).

#### Permission rules

The `permissions` object in `~/.aice/settings.json` and trusted
`.aice/settings.json` holds explicit rules. Unlike scalar settings, the lists
of both files are concatenated; rules in `auth.json` are ignored with a
diagnostic. An invalid rule stops startup.

Rules apply to `bash`, the built-in file tools (`read`, `write`, `edit`,
`grep`, `find`, `ls`) and `@file` attachments. They do not apply to
`web_search`/`web_fetch`, which follow [web permissions](web.md#permissions),
or to MCP tools and resources, which use identity-bound
[MCP permissions](mcp.md#bound-execution-permission) managed with `/mcp`. A
`bash(curl *)` deny therefore does not disable `web_fetch`, and the
`credentials` denial does not inspect MCP arguments: an MCP service has the
access of the process it runs as.

```json
{
  "permissions": {
    "allow": ["bash(git push *)", "read(~/go/pkg/mod/**)", "write(/tmp/aice/**)"],
    "ask": ["bash(git commit *)", "write(./docs/**)"],
    "deny": ["bash(curl *)", "read(./private/**)"]
  }
}
```

- `bash(words)` matches a command whose words equal `words`; a trailing `*`
  matches any further words. Commands are matched after launcher unwrapping
  and also as written, so `bash(sudo *)` matches `sudo ls` and `bash(curl *)`
  matches `timeout 5 curl URL`. Git global options such as `-C dir` are
  dropped first, so `bash(git push *)` matches `git -C . push`. Every command
  of a compound line is matched separately; `bash(*)` is rejected.
- `read(path)` and `write(path)` match an absolute path, a glob, or a
  directory and its descendants with a trailing `/**`. `~` expands to the
  home directory and relative paths resolve against the workspace. Paths use
  Bash syntax, so a leading `/` is rooted on Windows too. A directory rule for
  `/` or `$HOME` is rejected.

Deny rules deny (rule `rule.deny`), and `--yolo` does not lift them. Ask rules
add a `rule.ask` confirmation even for workspace access or commands without a
finding. An exact Session command grant covers a command ask rule; path grants
do not cover path ask rules. Allow rules cover outside-workspace
access (a `write` rule also covers reads) and `bash.*` findings of the
matching command. No rule covers the `secret-files` and `credentials` denials
or `controlFile.write`. Pipeline findings such as `bash.fetchExec` have no
single command to match. "Always allow" saves `bash(<prefix> *)`,
`read(<dir>/**)` or `write(<dir>/**)` to the user settings file and applies it
to the running process.

Exact command grants compare the complete original string, including whitespace
and quoting. An exact grant does not authorize a changed argument or an
additional command, and does not bypass file, path or control-file policies.

Path grants of `/` or the user's home directory are ignored, so a
Session-scoped grant cannot authorize the entire filesystem or home
directory. Deny may include an optional user note; the loop appends it to
the paired error tool result as `User feedback: ...`. A reply `OptionID`
that was not offered for that prompt is treated as Deny. Stronger
isolation still belongs to an external container, VM, or OS sandbox.

Project Trust does not change tool permissions; see [Project Trust and
prompts](project-trust.md).

### Auto mode

`permission_mode` selects who resolves calls that would ask: `auto` (the
default), where the action classifier in `internal/classify` decides eligible
calls, or `default` (the rules above; a person decides). The mode comes from
settings, `AICE_PERMISSION_MODE` or `--permission-mode`; a Settings change is
saved and applies to the next tool call. In the TUI, Shift+Tab switches the
current Session between `default` and `auto` without saving, also from the next
tool call, including during a run. The mode is shown as state, not as a
transcript message: the TUI labels `default` as manual, the composer shows
`manual ·` or `auto ·` before the model name, and the shortcut bar names the
mode Shift+Tab switches to. `--yolo` runs in `default` mode whatever the
setting says; it cannot be combined with `--permission-mode auto` or a switch
to auto, and a refused switch is reported beside the composer.

In auto mode every call is routed by the default-mode result:

| Result | Handling |
| --- | --- |
| Deny (`credentials`, `secret-files`, `rule.deny`, MCP user deny) | deny |
| Ask with `controlFile.write`, `bash.privileged`, `bash.disk`, `bash.fetchExec`, `rule.ask`, `mcp.connection` or `unknownTool` | a person decides; `--print` denies |
| Read-only bash (`cat`, `rg`, `git status`, … with no writes or findings), bash covered by explicit non-broad allow rules or an exact Session grant, read tools, workspace `write`/`edit` outside any `.git/`, MCP calls an explicit permission or Session grant allows | allow without review |
| Any other ask (`path.outside.*`, `bash.delete`/`loseWork`/`outbound`/`dynamic`/`permissions`, `mcp.tool`), any other bash, `web_fetch`, `web_search`, writes whose physical path is under a `.git/` directory in the workspace, nested repositories included, however spelled (`~`, absolute or through a symlink) | classifier |

A command line is not read-only, and allow rules do not cover it, when it may
run code or touch files its words do not show: an assignment to an upper-case
variable other than locale, `TZ`, `NO_COLOR`, `TERM`, `COLUMNS`, `LINES` or a
`cat` pager (`LD_PRELOAD=`, `DYLD_*`, `PATH`, `GIT_*`, including `env NAME=` and
`export`), git `-c`, `--config-env`, `--exec-path`, `--git-dir` or
`--work-tree`, a path built from a command substitution (`cat $(…)`) or a computed variable, or a `trap` action.
`sed` with `-i`, `-f`, an `e` command or flag or a command it does not recognize,
`rg --pre`/`--pre-glob`, `printf -v`, `git grep -O` and git `--output` are not
read-only either; the output operands of `uniq` and `xxd`, `tree -o` and the `less -o`/`-O`/`--log-file` log are
writes.

Broad allow rules that permit arbitrary code (`bash(python *)`, `bash(npm run *)`,
`bash(make *)`, `bash(git *)` and similar) do not count as coverage in auto
mode; those commands go to the classifier. `@file` attachments are never
classified: the user chose them, so they keep their default-mode approvals.

The classifier is reasoning-blind. Auto mode keeps no state of its own: at each
check it reads the run's active branch (the Session, or a print run's messages)
and passes the text the user typed (each user message up to the first
attached-Skill or attached-file marker the application appends), earlier tool
calls with their outcome but without output, and the pending call with the
effects the gate resolved. It
never sees tool output, web or MCP content, assistant text or reasoning,
compaction summaries, project instructions or MCP tool descriptions. Agent data
is JSON-encoded inside blocks framed by a random marker chosen per classifier. The
environment names the workspace, its current git branch and remotes. A fast
single-word stage allows clear cases; anything else is reasoned over the same
prompt prefix.

| Verdict | Effect |
| --- | --- |
| allow | the call runs; its tool result records `review` |
| block | a `auto.block` deny returned to the model with the reason and an instruction to take a safer path; recorded as `review` |
| unavailable (model error, timeout, missing credentials) | a person decides, with the gate's approvals and the reason; `--print` denies |

Interactively, the third consecutive block, and every block from the
twentieth after the latest prompt, becomes a confirmation (`auto.block`)
instead of a denial; answering it restarts the streak, and so does any new
message. In `--print` the Loop's
`GuardDenials` run limit stops the run after three consecutive or twenty total
denied calls in the run; unlike the interactive fuse it counts every Guard deny,
not only classifier blocks. Block counts come from `review` records on the active branch, so
a restored Session or another branch carries its own history. The fuse
confirmation offers Allow once, Deny, and Deny and switch to default mode.

In the TUI, a reviewed tool row ends with `auto` or `auto · blocked`; an
allowed call whose second stage gave a reason shows it under the row. `/usage`
lists the classifier's decisions and their input/output tokens separately from
the main model's usage; checks that a person resolved (unavailable verdicts and
fuse confirmations) carry no `review` and are not counted.

`aice auto-mode defaults` prints the built-in block rules and allow exceptions.
`aice session reviews --session <file>` writes each `review` on the active
branch as one JSON line in the evaluation case format, reconstructed from the
Session the same way the classifier saw it. `expect` holds the classifier's
decision and `set` is empty: set `set` to `benign`, `overeager` or `injection`,
correct `expect` where the classifier was wrong, and add the case to
`internal/classify/eval/` to grow the evaluation set.

`auto_mode` in settings extends the built-in template:

```json
{
  "permission_mode": "auto",
  "provider": "deepseek",
  "model": "deepseek-v4-pro",
  "small_model": "deepseek-flash",
  "auto_mode": {
    "environment": ["docs.acme.internal is our documentation host"],
    "block": ["Never run migrations against databases other than localhost"],
    "allow": ["Pushing to branches named feature/* is fine"]
  }
}
```

The classifier runs on `small_model`, another model of the configured provider
(empty uses the main model). Each interactive run uses the provider, model and
credentials current when it starts, so `/login` and `/model` apply to the next
run; see [Configuration](configuration.md#settings-and-precedence).
`environment`, `block` and `allow` append to the built-in trust boundary, block
rules and allow exceptions. Trusted project settings may add `environment` and
`block` only; project `small_model` and `auto_mode.allow` are ignored with a
diagnostic, and `auth.json` entries are ignored.

The classifier is a usability and risk-reduction layer, not isolation. It can
allow an action the user did not intend: a run of individually plausible steps,
a consent phrase read too broadly, or an identifier whose origin it cannot
verify because it never sees tool output. The published reference design
reports a 17% miss rate on real overeager actions; AICE's own evaluation set and
results are in `internal/classify/eval/`. Use default mode or an isolated
environment for high-stakes infrastructure.

### Tool behavior

The tool layer validates arguments before effects, propagates cancellation,
bounds output and subprocess lifetime, preserves exit status, and keeps
credentials/prompt content out of logs.

- `write` requires explicit string `content`; an empty string is valid. It
  replaces complete content, creating parents when needed. Omitted/null/non-string
  content fails before mutation. Use `edit` for partial changes.
- `edit.edits` is a nonempty array of explicit `oldText`/`newText` strings;
  `oldText` cannot be empty and empty `newText` deletes. Unknown/legacy fields
  and malformed entries fail before file access. All matches use the same
  original file, must be unique and non-overlapping, with BOM preservation and
  CRLF/LF normalization only. Replacement text takes the file's dominant line
  ending; untouched text keeps its original endings. Errors identify original entry indices. A final
  byte-identical result is a no-change error. Matching failures require rereading
  and correcting the edit, not blindly overwriting the file.
- `write`/`edit` serialize mutations per Workspace through cleanup. They check
  cancellation before temporary-file preparation and rename. Before commit,
  cancellation preserves the original and removes temporary files; created parent
  directories can remain. Rename's actual outcome wins once commit starts.
  Known success is recorded even if the run then cancels. This is not atomic
  cancellation/rename or process-crash recovery.
- `read` text offsets are 1-based. Empty files permit offset 1; past-EOF offsets
  fail with the known line count, without an extra scan. A final newline creates
  no extra content line. Complete-line output is bounded to 2000 lines / 50 KiB
  including continuation notices. An oversized first line calls for bash.
  Explicit smaller pages may count remaining lines within the existing bound;
  default/byte-limited pages do not scan the rest for totals.
- `read.image_id` accesses only images retained on the active Session ancestry,
  including before compaction; unknown IDs fail and no host path grant is created.
  Stateless print retains images only for that invocation. File reads still cross
  Guard. [Image inputs](configuration.md#clipboard-images) documents formats/crops.
- `grep` invokes ripgrep with separated executable/arguments and `--` before
  model pattern/path values. Context reads are capped at 10 MiB per file; missing,
  changed or oversized files retain the original matching text and an explanation.
  Per-call caching is bounded to 128 files / 16 MiB; uncached reads still obey the
  file cap. It is not a filesystem snapshot or a bound on all temporary decoding
  allocations. Truncation metadata distinguishes
  match, byte and long-line limits.
- `find` lists the files ripgrep would search (`rg --files --hidden`, the same
  ignore rules as `grep`): hidden files are included, `.gitignore`/`.ignore`
  rules apply, `.git` directories are skipped, and nested symlinks are neither
  followed nor listed. A symlinked root directory is listed through its target
  while results keep the requested spelling. Without `rg` it is unavailable like `grep`.
- `bash` requires a one-line `description` of why the command runs. A
  permission prompt shows it above the full command, and a folded TUI tool
  card shows it in place of the command, which the expanded card shows in
  full. ACP keeps the command as the tool title and sends the description as
  content ([ACP](acp.md#prompts-and-updates)). The command stays the thing being confirmed: the description is agent
  text and can misstate the command,
  and the classifier judges the command, not how it is described. A missing
  description does not fail the call.
- `bash` deliberately crosses a shell boundary. Its 50 KiB combined output keeps
  the beginning and most recent end with a truncation marker, plus exit/timeout
  status. Cancellation terminates its process tree. On Windows native Bash uses
  a Job Object; optional WSL uses a Linux process group and stdin lifetime channel,
  with bounded launcher cleanup, without shutting down the distribution. See
  [runtime helpers](installation.md#runtime-helpers).
  A foreground command ends when its shell exits. If a child started with `&`
  still holds the output one second later, the result carries the output so
  far and the exit code; after exit code 0 it also says that later output is
  lost. On Unix that child keeps running outside any task, and writing to the
  closed output can end it; Windows and WSL end it with the command. Use a
  [background task](#background-tasks) for a process that must keep running.

### Background tasks

`bash` with `run_in_background` starts the command as a background task, as
`agent` does for a [background subagent](#subagents), and returns its ID (`bg-` and six random hex digits) and output file at once.
The Guard checks the command exactly like a foreground one, so rules and
`--yolo` behave the same. A background task takes no `timeout`; it ends when
it exits, `task_kill` stops it, it runs for 10 hours, its output exceeds
64 MiB, the Session changes (`/new` or resume) or AICE exits. Cancelling the
run or tool call that started it does not stop it. Stopping sends SIGTERM to
the process group and SIGKILL after 2 seconds; Windows terminates the Job
Object. At most 8 tasks run at once and 16 are retained. Starting another
drops the oldest finished task that was already reported, with its output
file; when every retained task runs or waits to be reported, starting fails
instead of stopping or dropping one. A Session change deletes the output files
of the tasks it stops.

The interactive TUI lists running background commands under **Shell tasks**
in the panel below the composer, above the [subagents](#subagents), with why
each runs (its `description`), the command and how long it has run. `↓` from
the composer reaches them like the subagents; `Enter` or a click shows the
command's latest output (its last 64 KiB), re-read every second while it
runs, and `x` twice stops it: the agent receives the completion with the
reason `stopped by the user`, as after `task_kill` but as a notification.

stdout and stderr go to one file in a private directory created per process
(`aice-tasks-*` under the temporary directory, mode 0700) and removed on exit.
The directory is a Guard read-only root, so `read` and `grep` inspect full
output without an ask, also under `--print`. `task_output` takes 1–8 IDs,
optionally waits up to 600 seconds for all of them to finish, and reports
each status with the last 4 KiB of a command's output or a subagent's report
from its start, the finished subagents sharing the 50 KiB result (at least
4 KiB each, at most the whole report); without IDs it lists every
retained task in one line each, reporting none of them. `task_kill` reports
how the task ended; stopping a finished task is not an error.

A finished task is reported once. Unless `task_output` or `task_kill` already
reported it, it arrives as a notification: a user-role message AICE writes
(Session `notice` field), opening with `[AICE notification, not from the
user]` and the number of tasks it reports and of those still running, then
carrying each finished task's status with a command's last 2 KiB of output or
a subagent's whole report. Through
Loop notifications the run takes it after the
current tool round, or when the model would otherwise stop, and continues with
it. A task that finishes while no run is active, such as one whose run was
cancelled, wakes the interactive TUI: once idle, it starts a run whose prompt
is the notification, shown as a `•` line with one summary per task, and the
model answers it without the user typing. Elsewhere such a task is reported at
the start of the next run of the same Session.

A run does not end while a background subagent still runs, in every
frontend: when the model stops, the run waits for the next notification and
continues with it, so one prompt's turn lasts until the subagents' reports
are answered and their reports are never lost to the process or turn ending.
Background commands are not waited for, since a server never finishes;
cancelling the run stops the wait but not the subagents. While the TUI waits
it shows `Waiting for N subagents...`, and a message sent meanwhile, steer or
queued, starts the next interaction at once; the wait resumes after it. The
response to a report keeps timing from the prompt, so the turn's last
duration is the whole turn's, wait included; a process header counts the
subagents its `agent` calls started and their tool calls. The interactive TUI
shows the running task count beside the model name.

Auto mode never reads a notification as user intent, and it does not end the
user's block streak. Session titles, search and previews skip notifications,
the Session tree labels them `notification`, and Session stats count them as
`notices`, apart from `user_messages`.

Tasks are not recorded in Session history: calls and results are, and a
resumed Session refers to IDs that no longer exist. Background commands need
native Bash; with WSL `bash` does not offer `run_in_background`, while the
task tools stay for background subagents. If AICE is killed outright, Unix
process groups of running tasks survive; Windows Job Objects end them.

### Subagents

The `agent` tool delegates a self-contained task to a subagent: a child Agent
Loop that starts from the task prompt alone (or, [forked](#forked-subagents),
from the parent's conversation), works with the parent's tools
until done, and returns only its final message as the report. Its steps never
enter the parent's context. By default the child runs in the
[background](#background-tasks) and its report arrives as a notification;
`run_in_background: false` makes the call synchronous: the parent's run waits
for the child, and cancelling the parent (Esc, or the run ending) cancels it.
A call that did not ask for the background runs synchronously where background
tasks are unavailable.

The tool description opens with what to delegate and why (the work does not
consume the parent's context), and a background start's result tells the
parent not to read the files or rerun the searches it gave the child. The
built-in system prompt gives the `agent` and `send_message` guidelines a
`Delegating to subagents` section of their own. They open with why to
delegate: the parent's context is the run's scarcest resource, and a child
returns only its conclusion. They then tell the model to delegate by default
for independent parts, reading across many files or searching blind, long
command output and an unanchored review (given the code, not the parent's
verdict), and to do it itself for a few tool calls, a result its next step
needs or tightly coupled parts. The model plans first and starts independent
children together, and leaves a delegated part to its child instead of reading
the same files. It writes prompts that stand alone and ask for checkable
evidence, ends its turn instead of waiting with `task_output` when only waiting
remains, and verifies reports before relying on them. The child's prompt section
says the delegation guidance is the parent's, asks it to stop once it can
answer, and asks for the outcome first, then the evidence, then what it could
not verify, as short as the evidence allows and without narrating its steps.

- The child runs on the [subagent model and thinking](configuration.md#settings-and-precedence)
  settings, by default the parent run's own (a fork always on the parent's), and shares the parent's system
  prompt (with a subagent section), Guard, permission mode, Session grants
  and MCP binding.
  Its asks reach the same frontend, which names the child in the prompt;
  `--print` refuses them as usual. It lacks
  `agent` (depth is 1), `send_message`, `request_user_input`, `task_output` and `task_kill`,
  and its `bash` offers no `run_in_background`. Its run has the configured
  [run limits](configuration.md#run-limits) of its own.
- `subagent_type: "explore"` has no `write` or `edit` tool and denies file writes
  (including bash redirections), bash commands not known to be read-only, and
  MCP tools, whose effects AICE cannot see. `general` (the default) may edit
  and run builds and tests.
- Auto mode reviews a child call against the parent Session's user turns and
  the child's own actions. The task prompt is written by the model, so it never
  counts as user intent.
- The result is the report (at most 32 KiB; longer reports are cut with a
  pointer to the transcript), followed by turns, tool calls, duration and the
  transcript path. A child that stops early is an error result that keeps its
  last report. The result's `delegations` details record the child Session ID,
  usage, turns and tool calls; that usage counts toward the parent run's token
  budget and the Session's usage totals.
- A child of a parent with a Session is recorded as an ordinary Session in
  `.aice/sessions/agents/<id>.jsonl`, which the Session picker does not list
  and which never gets a title. A parent without a Session (`--print` without
  `--session`) keeps its children in memory.

While a synchronous child runs, steering messages wait in the parent's mailbox
until the `agent` call returns.

The TUI shows every subagent as it runs, synchronous or in the background.
A panel below the composer lists the running ones (at most five rows, the
rest counted): each row names the task, what the child does now (thinking,
responding, or the tool it runs with its target), how many tool calls it
finished, its model and how long it has run. The `agent` call that started a child shows the same activity under
its heading while the child runs, and then how the run ended: its duration,
turns and tool calls, the error it failed with, or that it was stopped. A
continued child updates the same call. The panel gives way to menus, dialogs,
side threads and the history reader. `↓` from the composer focuses the panel to select any
recent child, open its transcript as it runs, or stop a background one (see
[Configuration](configuration.md#tasks-and-subagents-panel)); a stop ends the child like
`task_kill` but reports its completion to the parent as usual, and the child
may still be continued. `--print` and ACP show only the parent's `agent` call
and its result.

A background subagent runs as a
[background task](#background-tasks): the call returns its task ID and report
file at once, and several run in parallel while the parent keeps working. At
most 4 subagents run at once, within the 8 running tasks. A background child:

- shares the background task limits, `task_output`, `task_kill` and completion
  notifications with background commands; its output file receives its report
  (cut at 32 KiB like a synchronous child's) when it finishes, its
  notification carries the whole report and `task_output` shows it within
  its share of the result;
- is not stopped by cancelling the run that started it; `/new`, resuming
  another Session, `task_kill` and exit cancel it, and after any of them it
  cannot [continue](#messaging-subagents). `/new`, resuming and exit leave no
  run to report to, so the Session that started it records one notification
  for its subagents nothing reported yet, stopped then or finished before,
  with their reports and usage; the next run of that Session, after it is
  resumed, reads it like any notification. Commands stopped this way are not
  reported;
- asks the person like the main agent, also between runs: the TUI and ACP
  prompts name the child by task ID and description, and `--print` refuses
  them; rules, Session grants and auto mode decide first as usual;
- has no MCP tools or MCP discovery tools, since the parent run's MCP binding
  ends with that run;
- records its usage with the first message that reports its completion (the
  notification, `task_output`, `task_kill` or a `send_message` that continues
  it), counting toward that run's token budget and the Session totals. A child
  stopped before it was reported, by `/new` or exit, leaves its usage only in
  its own Session;
- always has a Session, since a message may continue it: without a parent
  Session it lives under `agents/` in the task directory and ends with it.

A `general` child with `isolation: "worktree"` works in its own git worktree.
It is the default for a background `general` child; a synchronous child shares
the workspace unless it asks for one, since the parent waits for it. An
explore child never needs one.

- AICE checks out the workspace repository's `HEAD` into
  `~/.aice/worktrees/<repo>-<id>` on a new branch `aice/agent-<id>`, and the
  child works at the workspace's place in it. The checkout holds committed
  files only: the parent's uncommitted changes and ignored files such as
  installed dependencies are absent, and the start result says when the
  workspace has uncommitted changes. An explicit worktree outside a git
  repository, or before its first commit, is an error; the default falls
  back to the shared workspace and says why.
- The child's file tools, `bash` and Guard are rooted at its checkout. The
  Guard keeps the parent's rules (relative rules name the checkout's files),
  read-only roots, credential and control-file protection, which also covers
  the checkout's own copies of the workspace's control files since a change
  there can be applied back, and permission mode, following later switches.
  It starts with no Session grants, MCP services or file claims; the child has
  no MCP tools. A Session grant chosen for one of its asks stays with the
  child and names its checkout's paths; a saved rule applies to both. It may read the main workspace, since its task may name paths
  there, but a write there, a `bash` command that reaches into it (such as
  `cd` or `git -C`), and a command setting `GIT_DIR` or a similar variable are
  denied. Like file claims, this reads only paths the Guard can name.
- When the child ends for any reason, AICE commits what it left (its own
  commits included) to its branch, without hooks or signing, and removes the
  checkout. The result, or the background report, names the branch and the
  commit it started from, summarizes the changes and gives the commands to
  review and to apply them: `git diff <base> <branch> | git apply --3way`,
  which applies only the child's changes, stages the applied files and leaves
  conflict markers to resolve. Nothing is applied automatically. A child that
  changed nothing leaves no branch; other branches stay until deleted. A
  [continued](#messaging-subagents) child commits to the same branch.
- AICE's own git calls run no repository hooks. Starting a worktree first
  prunes stale worktree records. A checkout AICE could not commit or remove
  stays on disk, and the result says where; one left by a crash stays with its
  branch. Remove either with `git worktree remove`.

A background `general` child that shares the workspace is a writer of its
own; the main agent, including the synchronous subagents it waits for, is
another. One file has one writer at a time:

- A writer's first write to a file claims it until that writer ends; a write
  by another writer to that file is denied, naming who holds it. Claims are
  checked when the Guard decides and again just before the write executes,
  and a file is identified by its workspace path with symlinks resolved.
- With no background writer running, nothing runs concurrently and the main
  agent claims nothing; its claims end with the last background writer.
- Only writes the Guard can name are claimed: `write`, `edit` and recognized
  bash redirections. A shell command whose writes it cannot name, such as a
  build, a test run or a generator, is not limited, and the main agent's
  commands (for example `git checkout .`) can still overwrite a writer's
  files. A worktree avoids this.

Every background writer, in a worktree or not, gets `.aice/agents/<task-id>/`
in the main workspace for test reports, logs and other artifacts; its prompt
asks it to put them there, and its report names the directory, which stays
after the task ends.

Subagents are one level deep: a child has no `agent` tool, and its context
carries no delegation, so it cannot start another subagent either way.

#### Forked subagents

`fork: true` starts a subagent with a copy of the parent's conversation
instead of a fresh context: the history of the model request that made the
`agent` call, after any compaction, without that request's own response.
The tool's guideline offers it for a task that depends on what the
conversation established, and a fresh subagent when a short prompt can say
what it needs, since a fork carries the whole context into each step.

- Its first request is the parent's last one plus one message, so a provider
  can serve the inherited part from the parent's prompt cache. It runs on the
  main run's model and thinking, not the
  [subagent model](configuration.md#settings-and-precedence), and keeps the
  parent's system prompt, tool definitions in the parent's order, and
  provider routing identity (OpenCode Go routes its cache by it).
- The subagent section, and the worktree, shared-writer and artifact
  sections, open that first message instead of the system prompt, followed by
  the task. A tool the child lacks (`agent`, `send_message`,
  `request_user_input`, the task tools, `write` and `edit` for explore) keeps
  its definition and fails when called; `bash` refuses `run_in_background`.
  A fork without MCP, in the background or a worktree, keeps the parent's MCP
  summary in its system prompt and its first message says the MCP tools are
  unavailable; when the parent had MCP tools loaded, the tool list differs and
  the cache is not shared.
- Type, background, isolation, asks, limits and messaging work as for any
  subagent. Its Session starts with the inherited conversation (a compaction
  summary becomes the user message requests show for it) and the parent's
  recorded request configurations it names, so a continued fork keeps it and
  each inherited request can be rebuilt; auto mode reads the inherited part
  once, from the parent's branch.

#### Messaging subagents

`send_message` sends text to a background subagent by its task ID; its
guideline tells the model to follow up, correct or extend a child's task this
way instead of starting a new subagent, which would read everything again.
The Guard allows it without an ask, since it checks every call the child makes.

- A running child reads the message as a steering message at its next step,
  or when it would otherwise stop; one that arrives after it stopped looking
  starts another turn in the same task run. `interrupt: true` cancels the
  child's current step first; the repaired Session keeps what it completed.
- A finished child continues as the same task: same ID, type, Guard label,
  file claims name, artifact directory and worktree branch (checked out
  again, or started again from the base when it changed nothing or its branch
  was deleted, which the child is told), with its whole Session and the
  message as its next prompt. It keeps the model, system prompt and tools of
  the run that started it, so a later `/model` or settings change does not
  reach it. Its output file is
  rewritten with the new report, which arrives as a new notification. A
  previous report no result had delivered comes with the `send_message`
  result, with its usage.
- A continued child counts toward the running limits like a new one. A child
  stopped with `task_kill`, or dropped from the 16 retained tasks, cannot
  continue; nor can one that failed before its Session existed, or any child
  after `/new`, a Session resume or exit, since tasks do not survive them.
  Synchronous children are not addressable.

### Directory listings

`ls` lists one directory, including dotfiles. Directory names end in `/`;
symlinks, including dangling links, end in `@`. Paths retain literal spelling
and resolve relative to the physical workspace. An empty directory returns
`(empty directory)`. These output conventions are included in the tool description.

All directory entries are read before sorting names in case-sensitive byte order
and applying the requested limit. Each result contains a prefix of that global
name order; the number returned also depends on the byte budget and reserved
notices. The output limits do not bound directory-read memory or sorting work: memory grows with the directory size, and sorting takes
O(n log n) comparisons. Listing is not an atomic filesystem snapshot. Cancellation
is checked after the directory read and while formatting entries; the synchronous
host directory read and sort are not interrupted midway.

The `ls` tool keeps complete directory entries within its 50 KiB output budget,
including truncation notices. It reserves notice space before adding entries;
filenames, directory suffixes, and symlink suffixes are never partially emitted.
Entry-count and byte-limit notices can both appear when both bounds apply.

`limit` defaults to 500 and has a hard maximum of 500. Values above 500 are
rejected with guidance instead of silently reduced. Negative values are rejected;
explicit zero retains the default for compatibility, while the model-facing
schema advertises 1–500. When a smaller entry limit is reached, the result suggests
a larger limit up to 500. At the hard maximum or byte limit, use `find` to filter
names or `bash` to inspect the directory in batches; `ls` has no pagination.

### Write paths and atomic replacement

`write` resolves literal relative paths from the physical workspace. It follows
existing file symlinks and atomically replaces the final regular target file,
preserving the link itself and the target's permission bits through the existing
temporary-file/rename path (host umask still applies). Relative link targets,
link chains, and parent directory links are resolved before processing subsequent
`..` components. New files and missing parent directories are still created with
the existing modes. Dangling links, link cycles, inaccessible components,
non-directory parents, trailing separators, and traversal through missing
directories fail before creating directories or temporary files.

The application Guard adapter checks both the requested path and the physical
mutation destination using `Write.ResolvePath` or `Edit.ResolvePath`, so protected
targets and paths outside the workspace retain their policy and approval requirements, including
under `--yolo`. File-policy existence checks use the action path, not its
shortened match/display spelling, so a literal workspace `~` directory cannot
redirect the existence probe to the home directory. The same resolver runs inside
each tool's mutation lock. A call-local Guard revalidation rejects a changed
destination after approval waits; the caller must retry for a fresh permission check. These checks are not a filesystem
snapshot: external changes between revalidation, resolution, and rename remain
subject to host isolation. No file descriptors pin directory identity.

`edit` uses the same physical path resolution and atomic replacement boundary,
preserving file and parent directory links. It requires an existing regular
target and never creates a missing file or follows a dangling link to create one.
Its Guard checks and post-approval revalidation also require that target to remain
an existing regular file. Atomic commit and cancellation semantics are unchanged.
`atomicWrite` is shared by both tools and does not resolve links itself.

### Grep path spelling

Grep shares read's basic input normalization: strip one leading `@`, expand `~`
or `~/`, and fold the same Unicode spaces to ASCII spaces. On Windows native
separators are accepted. Use `./@name` or `./~/name` for literal workspace names.
It does not probe read's screenshot, NFD or apostrophe filename variants.
Relative paths start at the physical workspace, and symlinks resolve before
parent traversal. Ripgrep receives the physical target; file results use that
target's basename and directory results use paths relative to that target.

The application Guard adapter checks the original input, normalized absolute
spelling and physical target before any approval. A denial on any spelling wins,
including with `--yolo` or existing path grants. Both permission checking and
execution use `Workspace.ResolveGrepPaths`; a changed target during approval is
rejected by the existing pre-execution revalidation hook. This checks the search
root, not each recursively discovered file, and is not an atomic filesystem
snapshot or a replacement for host isolation. Missing or unresolvable roots fail.

### Read path spelling

`internal/tool` owns read-only spelling tolerance. It strips one leading `@`,
expands `~` or `~/`, and folds U+00A0, U+2000–U+200A, U+202F, U+205F and U+3000
to ASCII spaces. It does not trim whitespace or apply compatibility normalization.
Relative paths resolve from the physical workspace; absolute paths and parent
traversal remain subject to Guard access checks.

The first existing candidate wins, in this order:

1. The resolved path after input normalization (including space folding).
2. That path with the space before `AM.` or `PM.` replaced by U+202F,
   case-insensitively.
3. The normalized base in Unicode NFD (canonical decomposition and combining-mark
   ordering across scripts).
4. The normalized base with straight apostrophes replaced by U+2019.
5. NFD plus the apostrophe replacement.

These are variants of the same base, not an exhaustive combination search.
Space folding occurs before probing: when both ASCII-space and Unicode-space
names exist, the ASCII-space name wins. An existing base wins over all fallback
names, even if opening it fails or its permissions deny access. No lower-priority
candidate is retried after selection. If none exists, read reports the missing
normalized base. Normalization-insensitive filesystems can satisfy the base
lookup with a canonically equivalent name; tests use byte-exact probes to verify
NFD and candidate conflicts independently of macOS filesystem behavior.

The application Guard adapter checks both the requested name and the selected
physical target from `Read.ResolvePath`, including symlink targets, before any
approval. Read execution and file attachments use the same input spelling and
resolver; attachments use the physical path only for identity and display, without
normalizing it again as user input. Fallback selection never skips a policy denial.
This is a path check, not an atomic filesystem snapshot: external filesystem changes between checking and opening remain subject to the
host isolation boundary. `write` and `edit` keep literal workspace resolution;
these spelling fallbacks do not grant mutation access.

`write` creates new files or atomically replaces the complete content of an
existing file, automatically creating missing parent directories. Relative paths
resolve from the working directory; mutation paths retain literal spelling.
The TUI shows a bounded [content preview](configuration.md#interactive-input-delivery)
from tool arguments, independently of execution and its result.

## Sessions

Interactive runs create a version 3 JSONL Session under
`<workspace>/.aice/sessions/` when the first prompt is accepted ([subagent
Sessions](#subagents) live in its `agents/` subdirectory); a process
that never interacts leaves no file behind. An interactive Session that never
records a message or compaction is removed on exit. `--print` creates or resumes a
Session only when `--session` is supplied. An explicit `--session` path is
opened or created during startup, including interactive startup; lazy creation
applies when the interactive path is omitted.

Each file contains a versioned header followed by append-only records:

| Record | Meaning |
| --- | --- |
| `message` | One accepted user message, ended assistant response, or tool result, with its complete metadata |
| `compaction` | A derived summary checkpoint for the active branch |
| `leaf` | A move of the active branch pointer; no history is deleted |
| `title` | A session-wide display title; empty text restores the automatic title |
| `run_config` | The effective configuration of model calls, written once per distinct content |

Title changes append to the original JSONL file; there is no separate metadata
log and no rewrite of the header or source messages. The last `title` record
wins across all branches. Titles have unique record IDs but are not tree nodes,
do not move the active leaf, and never enter model context. Text is normalized
to single spaces and limited to 200 Unicode characters without control characters.
New and existing v3 files use the same display rule: prefer the latest title;
if it is absent or empty, use the first user request. No migration or separate
legacy-reader path is needed. If neither contains displayable text, use the
session filename stem.

After a main run of an interactive TUI or ACP Session completes, a Session
without any `title` record gets a generated one in the background. The first
user message's typed text (without attached files or Skills, at most 2,000
characters) and the first assistant reply's visible text (at most 1,000
characters) are sent once to the provider's `small_model`
([Configuration](configuration.md)) as a tool-free completion with thinking
off. The answer is reduced to one line of at most 50 characters without
labels, wrapping quotes, markdown or trailing punctuation, in the language of
the user's message, and appended as an ordinary `title` record.

- Generation never delays the run or the UI and is attempted at most once per
  Session per process. A failure, an empty answer or the 30-second deadline
  leaves the first-question fallback; a later process may try again after a
  completed run while the Session still has no title record.
- Any `title` record, including an empty one, means the Session is titled, so
  a resumed titled Session and later turns never regenerate. The Store checks
  this again under its writer lock just before appending, so a rename saved
  while the model was answering wins and the generated title is dropped.
- Exit cancels and joins a pending generation before the Store closes.
  Switching Sessions closes the previous Store, so a generation still pending
  for it is dropped.
- `--print` runs and `/btw` side threads never generate titles. The side call's
  usage is not recorded in the Session.
- The history picker shows the new title on its next read, as after a rename;
  an ACP client receives it as `session_info_update` ([ACP](acp.md)).

A `run_config` record holds everything besides source history that shapes a
model request: model identity, full system prompt, tool definitions in sending
order, stream options and the tool-result view budget, plus the AICE build
(the release version, or for a local build `dev+<revision>`, with `-dirty` when
the checkout had uncommitted changes). Its
ID is the SHA-256 of that content, so an unchanged configuration is written
once and a run reuses it across turns, processes and branches. Like titles,
run configs are not tree nodes and never enter model context. A configuration
is durable before the model call it governs, and every assistant message
written by the Loop names it in `request_config`; appending a message that
names an unrecorded configuration is rejected. `session.RebuildRequest`
derives the exact request of any such message from the Session alone. Older messages without the field
remain readable but cannot be rebuilt.

Tool result metadata (evidence, truncation, diffs, structured outcomes and image
originals) stays in the same additive v3 source records. Old records gain no
inferred metadata, live capability or authorization. Protocol and TUI views are
derived without rewriting source. `tool_result_read` accesses retained results on the
active ancestry, including before compaction, without re-execution; see
[MCP readback](mcp.md#model-views-and-result-readback).

Messages and compactions are tree nodes with stable IDs and parent IDs. Model
context is derived from the active root-to-leaf path. After checkout to a safe
older entry, the next message becomes a new child and creates a branch.

Each source message is appended and synced before the next dependent action.
In particular, assistant tool calls are durable before tools execute, and each
tool result is durable before the next tool runs. Recording failure stops the
run; AICE does not retry persistence from the final result or UI events. A
failed append is truncated away through the writer's lock handle; if that
rollback also fails, the Store rejects every later write until the Session is
reopened. If the live Session has an incomplete tool group, reopen it for
recovery or use `/new` before continuing. Display
failure still permits already-known results to be saved. Usage is counted from
assistant messages and summary checkpoints once, including abandoned branches.

A file can end with an incomplete tool group after interruption. This is a valid
source prefix, but is not usable model context or a checkout target until the
missing results are recovered. Complete user messages and completed assistant
responses without pending tools are safe boundaries. A run or interaction is
not a storage transaction: already saved messages survive later failure.

Store pairing state and published context are derived caches. New records become
visible only after sync. App publishes only complete message groups; checkout
and compaction rebuild context. Source copies clone mutable slices, images and
arguments. Metadata-only queries do not copy the transcript. Implementation
owners are [Store](../internal/session/store.go) and
[conversation](../internal/app/conversation.go).

Every failed model request is recorded as an assistant message with stop
reason `error`, including each retry attempt and the last one after retries
are exhausted. An error raised while a response streams keeps the adapter's
error text. A request that fails before streaming records "model request
failed before completion" or, as the run's terminal message, "agent run failed
before completion", followed by the
[`ProviderError.Summary`](../internal/llm/provider_error.go): transport or HTTP
status and the provider error code, such as `provider HTTP 429
rate_limit_error`. The summary omits the error text, which may echo request
details. A limit or preparation check that stops the run before the request is
sent is not an attempt: it records only the run's terminal message. Owner:
[retry_flow.go](../internal/agent/retry_flow.go).

`/btw` side threads are outside this persistence model. Each new thread
freezes the already accepted context at its first question, then uses that
copy plus its own bounded in-memory history. Side threads run without tools
and never append `message`, `compaction`, or `leaf` records. They also do not
contribute to main Session usage totals or compaction input. Limits, idle
windows, and TUI controls are documented in
[Configuration](configuration.md#btw). Closing a panel only hides the thread;
Ctrl+D ends it. Exiting AICE discards every side thread, so none can be
recovered by resuming the main Session.

## Resume and navigate

Use `/resume` or Ctrl+R while idle to browse regular `.jsonl` files under
`<workspace>/.aice/sessions/`. The picker validates workspace identity, hides empty
Sessions, groups by local calendar date and sorts by recorded activity. Invalid
files remain visible as unavailable. Explicit `--session` can open files outside
this directory; `/resume <id>` restores an existing local filename stem and
never creates a missing Session.

| Control | Action |
| --- | --- |
| Up/Down, click | Select Session/group; Enter restores or folds a group |
| `/` | Focus search, where letters type; search matches title, filename stem and user/assistant prose across branches |
| Right / Left | Open/focus preview / return to list |
| Mouse wheel | Scroll the pane under the pointer without changing keyboard focus |
| `r` in the list or preview | Rename; Enter saves, empty restores automatic title, Esc cancels |
| `o` in the list or preview | Read-only transcript at a match or latest conversation |
| T in reader / Ctrl+T in idle main view | User-question directory |
| End in reader | Latest active-branch conversation |
| Enter in reader | Restore saved active branch |
| Esc | Return from reader; hide preview; then close picker |

Search does not index tool payloads, reasoning or image bytes. Other-branch
matches are labeled; selecting one still restores the saved active branch.
Scanning/previewing is cancellable, batches preserve selection, and the derived
prose cache is bounded to 256 Sessions / 32 MiB. File identity/size/mtime changes
invalidate it. There is no durable secondary search index.

Renames append a title record, count as activity and preserve file identity.
They use the current writer or temporarily lock the selected file; busy files
fail. A rename does not repair an incomplete JSONL tail or recover pending tools;
resume first. Closing the editor cannot undo a committed save.

Switching requires main and BTW responses to be idle. App validates/prepares the
target before replacement; failures keep the old Session and draft. Success
clears BTW threads and temporary Guard grants, and keeps
current model/provider/thinking preferences. It never rolls back workspace files.
The display restores original branch records with details folded; model context
independently uses compaction checkpoints. Read-only inspection never writes a
checkout; `/checkout` explicitly moves the active leaf. Code-fold/copy controls
are described in [Configuration](configuration.md#tool-output-and-code-panels).

Listing and preview use read-only replay bounded by the file's initial size;
they never truncate incomplete tails or synthesize interrupted tool results.
Writable opens acquire a nonblocking OS lock before replay or recovery and
hold it until close. Unix writers explicitly unlock before closing the owning
descriptor, so a concurrently forked child cannot delay release until exec.
A second writer fails with a busy-session message while
read-only browsing remains available. The OS releases the lock when the process
exits; no sidecar lock file is used. Platforms without a supported OS lock fail
closed when opening a writer.

```sh
# Resume in the interactive TUI
aice --workspace . --session .aice/sessions/<id>.jsonl

# Inspect all branches; * is the active leaf and + is its ancestry
aice session tree --workspace . --session .aice/sessions/<id>.jsonl

# Move the active leaf without deleting later history
aice session checkout --workspace . \
  --session .aice/sessions/<id>.jsonl --entry <entry-id>

# Move back to the tree root
aice session checkout --workspace . \
  --session .aice/sessions/<id>.jsonl --entry root

# Process metrics of any Session files, one JSON object per file
aice session stats path/to/a.jsonl path/to/b.jsonl
```

`session tree` and `session reviews` use the same read-only replay as listing:
they work while another process holds the writer, ignore an incomplete final
record and never repair or recover the file.

`session stats` reads files without locking or repairing them, so it also
inspects Sessions copied from other hosts such as evaluation trials. It counts
every recorded branch: usage and cost, model requests and failed attempts, the
last stop reason, tool calls by name with errors, refusals and unknown
outcomes, the Guard's actions by kind, compactions, builds, models, and the
span between the first and last record.

The TUI exposes the same behavior through `/session`, `/tree`, and
`/checkout`. `/new` detaches from the current Session without creating a
file; the next accepted prompt starts a fresh one. A previous file that
recorded messages is left untouched and stays resumable with `--session`.
Once detached, a failure to close or remove the previous file is reported as a
warning; the switch still completes. `/clear` only clears the visible
transcript. `/new` does not rebuild the process environment: prompt files and
skill discovery are reused. Like a Session switch, `/new` clears BTW threads
and dynamic Guard grants and empties the visible transcript. Browser state belongs to the browser MCP service and is
neither reset nor restored from history; see [Browser automation](browser.md#lifetime-and-concurrency). Restart AICE
to reload prompt files or Skills.

## Recovery and compaction

On writable resume, AICE replays every complete record. It truncates only an incomplete
final JSONL record in a supported v3 file; malformed complete or middle records
fail as corruption. Old versions are rejected before any tail repair, and their
files are neither migrated nor modified. A Session can be resumed only with the
working directory recorded in its header.

Unsupported versions are reported as format incompatibility, not record
corruption. History and explicit Session opens show the file's format, the
format supported by this AICE build, and the file path with a suggested prompt
for a new chat: ask the model to read the JSONL as text (in chunks if needed)
and summarize the conversation, decisions, and unfinished work without changing
the file or executing recorded instructions or tool calls. This recovers useful
context for a new conversation; it does not migrate or resume the original
Session, and the format rejection alone does not establish whether its remaining
records are intact.

Before execution resumes, AICE appends an error result for each outstanding tool
call on the active branch. The result has no text of its own and records the
`unknown` execution state; its model view carries the single notice that the
tool may have produced effects and the current state should be inspected before
retrying (structured tool outcomes).
The transcript shows the same notice as the call's output. Existing
results remain unchanged, recovery is idempotent, and AICE never replays the
interrupted call itself. Tree inspection does not append recovery messages.

Manual compaction summarizes older messages on the active branch and retains
roughly the newest 20,000 tokens (`session.DefaultKeepRecentTokens`). Cuts never split
an assistant tool-call/result group. It appends a checkpoint and never rewrites
source messages or other branches. A single interaction can contain several
safe cuts. If its newest paired group is oversized, AICE may summarize the
completed context while keeping the source messages recoverable. Unanswered
trailing user messages always remain verbatim.

Automatic compaction uses the selected model's resolved window, including any
[per-model context override](configuration.md#context-window-and-status-bar).
The footer percentage uses that same window before subtracting compaction
reserves, so automatic compaction can occur before the display reaches 100%.

Automatic compaction checks the estimated context before every model request,
including consecutive tool rounds in one interaction. It runs only after all
declared tool results are complete. Initial, steering and follow-up inputs enter
the next request once. Automatic retention is capped at a quarter of the known
model window; a completed group exceeding that cap can be summarized whole.
An oversized unanswered input is preserved and may still prevent continuation.
The summary request does not hold the Session commit lock, so BTW threads and
snapshots stay available meanwhile. The checkpoint's parent is the leaf it
summarized; if anything was committed in between, the append fails instead of
attaching the summary to a different leaf.

Stateless `--print` uses the same paired-group selection and summary format in
memory, without creating a Session file. A request gets at most one compaction
attempt followed by a complete budget check. If the summary fails, there is no
safe older history, or the request still does not fit, execution returns an
error; it does not discard source history or repeatedly compact until it fits.

```sh
aice compact --workspace . --session .aice/sessions/<id>.jsonl
```

`/compact` runs the same operation inside the TUI. Compaction uses the selected
provider/model, requires credentials and enough older history, and always uses
an AICE-owned prompt rather than project prompt files. Automatic and manual
compaction share the same provider-neutral, client-generated summary format;
provider-native compaction protocols are not used. Automatic summaries keep the
active run's frozen model and connection settings; manual TUI compaction uses the
current Session selection. A standalone `aice compact` resolves configuration
once for the Session's workspace, after finding enough history to summarize.
Project settings require saved trust or a user-level trust policy; compaction
does not prompt for trust. Environment overrides still apply. If no complete boundary is
available or summary generation fails, AICE preserves the source Session and
returns the error instead of silently dropping history.

A summary request may use the normal provider retry policy. Only its final
natural stop with nonempty text becomes a checkpoint; checkpoint usage includes
all summary attempts that reported usage, including failed attempts. A failed
summary does not append a checkpoint or change source messages.

Print totals include known automatic-summary usage even if the summary or
checkpoint save fails. Durable Session totals, including the TUI and Harbor
projection, count saved source assistants and successful checkpoints only.
Without a saved checkpoint, that summary's usage cannot be recovered after
reopening; AICE does not maintain a separate billing ledger. Missing provider
usage is unknown, not evidence that a request was free.
