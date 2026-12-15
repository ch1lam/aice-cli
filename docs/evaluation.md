# Evaluation

AICE is evaluated as an ordinary [ACP](acp.md) agent. [Harbor](https://github.com/harbor-framework/harbor)
owns tasks, sandboxes, verifiers and the ATIF trajectory; AICE knows nothing
about Harbor and exposes only the protocol and its own Session. Every trial
keeps the native Session, so a result can be traced to each model input with
`session.RebuildRequest` ([Sessions](execution-sessions.md#sessions)).

## Running AICE in Harbor

[`evals/harbor/aice_acp.py`](../evals/harbor/aice_acp.py) subclasses Harbor's
generic `AcpAgent`. Harbor's binary distribution only downloads HTTPS archives,
so the subclass uploads a local build instead and runs:

```text
aice acp --workspace . --approve --session /logs/agent/aice-session.jsonl
```

`/logs/agent` is the trial's `agent/` directory, so the Session returns to the
host beside Harbor's `acp-events.jsonl` and `trajectory.json`. Harbor's `-m
provider/model` sets `AICE_PROVIDER` and `AICE_MODEL`; the runner then selects
the same value through the ACP model option. The agent always sets
`AICE_NO_UPDATE_CHECK=1`. Everything else, including the
ACP client and ATIF generation, is Harbor's.

Harbor runs its ACP client inside each task container. The subclass installs
that client's Python venv and CA certificates only when missing, without
recommended packages: Harbor's default installs `python3-pip` with a compiler
toolchain on every trial, which exceeded the agent setup timeout on a slow
package mirror. At startup AICE downloads its checksum-pinned helpers
([runtime helpers](installation.md#runtime-helpers)) into the container like on
any host, so tool behavior matches ordinary use.

Build both Linux binaries (ignored by git), then run from the repository root
with the provider key already exported in the shell. The single-quoted
`${...}` keeps the key out of the command line and the job directory; Harbor
resolves it from the environment when the trial starts.

```sh
for arch in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath \
    -o evals/harbor/bin/aice-linux-$arch ./cmd/aice
done
PYTHONPATH=. harbor run -c evals/harbor/tb21-dev.yaml \
  -a evals.harbor.aice_acp:AiceAcpAgent \
  -m opencode-go/deepseek-v4.1-flash \
  --ae 'AICE_OPENCODE_API_KEY=${AICE_OPENCODE_API_KEY}' \
  --ae AICE_THINKING=high \
  -n 4 -o jobs
```

`--ak binary_dir=<dir>` uploads binaries from another directory, for example a
baseline build. Validate a trajectory with Harbor's checker:

```sh
python -m harbor.utils.trajectory_validator jobs/<job>/<trial>/agent/trajectory.json
```

## Task sets

[`evals/harbor/tb21-dev.yaml`](../evals/harbor/tb21-dev.yaml) pins
Terminal-Bench 2.1 by digest and lists the development set: the 25 tasks whose
`sha256(name)` sorts first among tasks with an agent timeout of at most 1800 s,
at most 2 CPUs and 4 GiB memory, excluding tasks whose image cannot host
Harbor's ACP client (`qemu-alpine-ssh`: Debian 11 with Python 3.9; the client
needs 3.10). The rule is reproducible and independent of AICE results. The
full dataset is the acceptance set and runs only at milestones. The
[maintenance tasks](#maintenance-tasks) measure successive changes to one
program.

Harbor's agent, verifier and environment timeouts count wall-clock time, so a
host that sleeps during a job turns in-flight trials into timeouts and failed
model requests. Keep the host awake, and exclude trials that overlap a sleep
rather than scoring them.

## Comparing builds

An experiment runs a baseline and a candidate build on the same task set,
model and settings, each with `-k 3` or more attempts per task, and compares
them with [`evals/harbor/compare.py`](../evals/harbor/compare.py). Build the
baseline from a separate worktree so both binaries exist at once; each build
records itself in every Session as `dev+<revision>`, marked `-dirty` for
uncommitted changes, and the report lists the builds it found.

```sh
git worktree add ../aice-baseline <baseline-commit>
(cd ../aice-baseline && for arch in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath \
    -o "$OLDPWD/evals/harbor/bin-baseline/aice-linux-$arch" ./cmd/aice
done)
# Run the dev set twice, adding --ak binary_dir=evals/harbor/bin-baseline
# for the baseline and -k 3 -n 6 to both runs, then:
python3 evals/harbor/compare.py --baseline jobs/<baseline-job> \
  --candidate jobs/<candidate-job> [--exclude <trial> ...] [--json report.json]
```

`compare.py` runs `aice session stats` through `--aice` (default
`go run ./cmd/aice`).

A trial scores its verifier reward. Without a reward it scores 0 when the
agent ran and then timed out or exited with an error, and is otherwise an
infrastructure failure, excluded and listed. `--exclude` drops further trials,
such as those that overlapped a host sleep. The report gives:

- pass rates over the tasks scored on both sides, and their difference with a
  95% interval from a two-level bootstrap (tasks, then trials within a task);
- tasks whose pass rate changed;
- cost per solved task;
- mean paired per-task differences of process metrics from each trial's
  Session through `aice session stats`
  ([Sessions](execution-sessions.md#sessions)): cost, model requests, failed
  requests, tool calls, tool errors and duration.

Command timeouts inside a trial are not structured in the Session; a trial
timeout appears as the agent failure that scored it.

## Noise floor

An A/A comparison runs the same build as both baseline and candidate. Its
interval and changed tasks show how much two identical builds differ, and a
candidate's difference is only evidence when it clearly exceeds that.

The recorded A/A run used build `dev+0fdd7676963a` on the dev set with
opencode-go `deepseek-v4.1-flash`, reasoning high, `-k 3 -n 6`, the two jobs
five days apart:

| | Baseline | Candidate |
| --- | --- | --- |
| Pass rate (25 tasks) | 0.773 | 0.733 |
| Cost per solved task | $0.030 | $0.028 |

The difference was −0.040, 95% interval −0.180 to +0.087. Eight of 25 tasks
changed pass rate. The largest changes were `make-mips-interpreter` (3/3 to
0/3) and `adaptive-rejection-sampler` (2/3 to 0/3). On this set a difference
of about ±0.15 or less, or one task moving by up to three trials, is not
evidence. The candidate excludes four trials whose run ended after the
provider failed every retry of one request; with them scored as failures the
difference was −0.067. Before comparing, list trials whose Session ends with
`last_stop_reason` `error` and check their failed requests. A failed request's
`error_message` names the provider status and error code, such as
`provider HTTP 429 rate_limit_error`, which separates provider outages from
requests AICE built wrongly (see
[Sessions](execution-sessions.md#sessions)).

## Replaying a decision

A single model decision can be rerun without a full trial. A case in
[`evals/replay/cases.jsonl`](../evals/replay/cases.jsonl) names a trial's
Session (relative to the `jobs` directory, with its SHA-256), the assistant
message to replay, and rules for the replacement reply:

| Rule | Passes when |
| --- | --- |
| `call` | some tool call (of `tool`, when given) has arguments matching `pattern` |
| `no_call` | no such tool call exists |
| `text` / `no_text` | the reply's visible text matches / does not match `pattern` |

Arguments are matched as their JSON text with `<`, `>` and `&` unescaped.
The runner rebuilds the message's request from the Session with
`session.RebuildRequest`, checks that the recorded reply breaks a rule, then
calls the configured model once per run and judges each reply:

```sh
AICE_REPLAY_EVAL=1 AICE_PROVIDER=opencode-go AICE_MODEL=deepseek-v4.1-flash \
  AICE_REPLAY_PROMPT=current AICE_REPLAY_TOOLS=current \
  go test -tags=integration ./internal/app -run TestReplayEval -v
```

`AICE_REPLAY_PROMPT` and `AICE_REPLAY_TOOLS` choose `recorded` (default) or
`current`. Current takes this build's built-in system prompt base, up to its
workspace line, and the tool set `aice acp` offers without configuration; the
recorded workspace line, project instructions and Skills catalog are kept. On a
Session recorded by the same build, current reproduces the recorded request
exactly (`TestReplayCurrentPartsReproduceSameBuild`). Configuration comes from
the environment in an empty home. `AICE_REPLAY_RUNS` (default 3),
`AICE_REPLAY_FILTER` and `AICE_REPLAY_SESSIONS` adjust the run; results are
written to `evals/replay/results/`. Cases keep only identifiers and rules:
benchmark Sessions stay in the ignored `jobs` directory and are not committed.

## Change-check cases

[`evals/change_check`](../evals/change_check) measures the built-in
`check-change` Skill on commits of this repository with known stale or wrong
text. Each line of `cases.jsonl` names a commit and what it made false:

```json
{"id": "web-domain-lists-surface", "commit": "f673f2c", "set": "dev", "note": "...", "expect": [{"paths": ["docs/web.md"], "pattern": "settings\\.json` or `/web`", "kind": "written_wrong"}]}
```

Each case belongs to a `set`. Change the Skill only against `dev` cases and
report its effect on `holdout` cases, which it was never adjusted to; a case
moves to `dev` once a Skill change was made in response to it.

`expect` entries take `paths` (any one may hold the text), a regular expression
`pattern` over the text, `kind` (`written_wrong` or `left_stale`) and optional
`minor`; optional `reject` entries mark text a person ruled is not a finding.
The runner rebuilds the commit's parent in a temporary repository with the
change uncommitted, so the model sees neither the fix nor later history, runs
`aice --print --output-format json --approve` and reads the findings from the
reply's last `json` block:

```sh
go build -o /tmp/aice ./cmd/aice
AICE_CHANGE_CHECK_EVAL=1 AICE_PROVIDER=opencode-go AICE_MODEL=deepseek-v4.1-flash \
  AICE_THINKING=high AICE_SUBAGENT_THINKING=high \
  python3 -m evals.change_check.run --aice /tmp/aice
```

A finding counts for an entry when its path is listed and its quote matches the
pattern; a finding whose quote matches no entry counts when its location is
a line of the text. `report.json` in `evals/change_check/results/` gives
recall over non-minor entries, precision over findings that match an entry or a
`reject`, and total tokens including subagents. A run that ends in an error or
gives no finding list is listed under `failed` and left out of the scores;
rerun it with `--filter`. Findings that match neither are
listed as unlabeled for a person to label; add confirmed ones to `expect` and
rejected ones to `reject`. `--runs` (default 3), `--set`, `--filter` and `--timeout`
adjust the run. Configuration comes from the user's settings and the
environment; `--approve` also loads the replayed commit's project instructions.
The subagent does most of the search, so set `AICE_SUBAGENT_THINKING` as well:
a `subagent_thinking` in the user's settings otherwise applies. `report.json`
records the four model variables.

## Trajectory fidelity

Harbor derives ATIF from ACP updates: `function_name` is the ACP tool `kind`,
`arguments` the tool's `rawInput`, and cost comes from `usage_update`. Steps
have no timestamps or per-step usage. The native Session in the same trial is
the complete record.

## Maintenance tasks

[`evals/tasks`](../evals/tasks) holds Harbor tasks for successive maintenance
changes to one small program, a Go HTTP notes service and a Python CSV ledger
CLI:

| Task | Steps |
| --- | --- |
| `go-notes` | `create` the service, add `tags`, `refactor` without behavior change, add a `limit` |
| `python-ledger` | `create` the CLI, add refunds and a `minimum`, `refactor`, add a customer `prefix` |
| `go-notes-bugfix`, `python-ledger-bugfix` | one step: reproduce and fix a defect injected into a complete implementation |

A multi-step task keeps its environment across steps, so each step works on the
agent's own result from the previous one. Each step starts a new agent session,
with its own Session under `steps/<step>/agent/`, and its own verifier. A
defect cannot be injected into code the agent wrote, so the bug-fix tasks start
from a seed. Each step's instruction is the only specification the agent gets.
Acceptance tests, references and seeds stay out of the agent's workspace.

The verifier, `tests/verify.py` in each task, writes these rewards:

| Key | Meaning |
| --- | --- |
| `reward` | 1 when every acceptance test up to this step passes |
| `acceptance` | fraction of those tests passing |
| `earlier` | fraction of earlier steps' tests passing, whether improvements survive the next requirement; 1 on a first step |
| `own_tests` | 1 when the workspace has its own tests and they pass |
| `checks` | Go: 1 when `gofmt` and `go vet` are clean; Python: 1 when every file compiles |
| `changed_lines` | lines added plus removed during the step |

A trial's rewards are each key's mean over its steps. Acceptance tests use only
the public contract (the Go `NewHandler` HTTP handler, the Python
`python -m ledger` command), so any internal structure can pass. Readability is
not scored automatically; no model review runs in the verifier. Each step
saves the workspace it leaves under `steps/<step>/artifacts/app`. Review the
diff between `tags` (or `minimum`) and `refactor` for state ownership, change
locality and proportionate abstraction, and record the scores with examples
from the diff.

Run the tasks like the dev set, giving the directory instead of the
configuration:

```sh
PYTHONPATH=. harbor run -p evals/tasks -a evals.harbor.aice_acp:AiceAcpAgent \
  -m opencode-go/deepseek-v4.1-flash --ae 'AICE_OPENCODE_API_KEY=${AICE_OPENCODE_API_KEY}' \
  --ae AICE_THINKING=high -k 3
```

`compare.py` reads these trials too. It sums process metrics over a trial's
step Sessions and compares the non-`reward` keys as metrics. The task assets
check themselves without a model:

```sh
python3 -m unittest evals.tasks.test_tasks     # reference passes, seeds fail only their defect
harbor run -p evals/tasks -a oracle             # the same inside the task images
```

The oracle installs the reference at every step and scores `reward` 1. Its
`own_tests` is 0 because the reference has no tests of its own.

A step that fails leaves the next steps to build on incomplete code, and their
`earlier` drops. Before comparing, check each step's Session for a run that
ended in `error`, as for the [noise floor](#noise-floor). A `refactor` step that
changes nothing keeps `reward` at 1, so judge that step by its diff.
