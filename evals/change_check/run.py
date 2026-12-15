"""Replay commits with known stale text and score the check-change Skill.

Each case in cases.jsonl names a commit of this repository and the text that
commit made false. For every case and run, the runner rebuilds the commit's
parent in a temporary git repository with the change staged but uncommitted,
asks `aice --print` to check it with the check-change Skill, and matches the
reported findings against the case. Runs call a paid model, so they start only
with AICE_CHANGE_CHECK_EVAL=1; AICE_PROVIDER and AICE_MODEL choose the model.
Offline tests: python3 -m unittest evals.change_check.test_run.
"""

from __future__ import annotations

import argparse
import bisect
import json
import os
import re
import subprocess
import sys
import tempfile
import time
from dataclasses import dataclass, field
from pathlib import Path

KINDS = {"written_wrong", "left_stale"}
SETS = {"dev", "holdout"}
PROMPT = (
    "Use the check-change skill to check the uncommitted change in this repository. "
    "A person made this change: report findings and do not edit any file. "
    "After your report, give the findings once more as a single JSON array in a "
    "```json fenced block, each object with the keys location (path:line), quote, "
    "evidence, kind, confidence and fix; give an empty array when there are none."
)


@dataclass
class Expectation:
    paths: list[str]
    pattern: re.Pattern
    kind: str | None = None
    minor: bool = False


@dataclass
class Case:
    id: str
    commit: str
    set: str
    expect: list[Expectation]
    reject: list[Expectation] = field(default_factory=list)
    note: str = ""


def _expectation(raw: dict, where: str, needs_kind: bool) -> Expectation:
    paths = raw.get("paths")
    if not isinstance(paths, list) or not paths or not all(isinstance(p, str) and p for p in paths):
        raise ValueError(f"{where}: paths must be a non-empty list of strings")
    try:
        pattern = re.compile(raw["pattern"])
    except (KeyError, re.error, TypeError) as err:
        raise ValueError(f"{where}: invalid pattern: {err}") from err
    kind = raw.get("kind")
    if needs_kind and kind not in KINDS:
        raise ValueError(f"{where}: kind must be one of {sorted(KINDS)}")
    return Expectation(paths=paths, pattern=pattern, kind=kind, minor=bool(raw.get("minor", False)))


def load_cases(path: Path) -> list[Case]:
    cases, seen = [], set()
    for number, line in enumerate(path.read_text().splitlines(), 1):
        if not line.strip():
            continue
        raw = json.loads(line)
        where = f"{path.name}:{number}"
        case_id, commit = raw.get("id"), raw.get("commit")
        if not case_id or not commit:
            raise ValueError(f"{where}: id and commit are required")
        if raw.get("set") not in SETS:
            raise ValueError(f"{where}: set must be one of {sorted(SETS)}")
        if case_id in seen:
            raise ValueError(f"{where}: duplicate id {case_id}")
        seen.add(case_id)
        expect = [_expectation(e, f"{where} expect", True) for e in raw.get("expect", [])]
        if not expect:
            raise ValueError(f"{where}: expect must not be empty")
        reject = [_expectation(e, f"{where} reject", False) for e in raw.get("reject", [])]
        cases.append(Case(id=case_id, commit=commit, set=raw["set"], expect=expect, reject=reject, note=raw.get("note", "")))
    return cases


def git(args: list[str], cwd: Path, data: bytes | None = None) -> bytes:
    env = {**os.environ, "GIT_AUTHOR_NAME": "eval", "GIT_AUTHOR_EMAIL": "eval@example.invalid",
           "GIT_COMMITTER_NAME": "eval", "GIT_COMMITTER_EMAIL": "eval@example.invalid"}
    return subprocess.run(["git", *args], cwd=cwd, input=data, env=env, check=True, capture_output=True).stdout


def prepare(repo: Path, commit: str, workspace: Path) -> None:
    """Rebuild the parent of commit in workspace with commit's change staged."""
    archive = git(["archive", f"{commit}^"], repo)
    subprocess.run(["tar", "-x", "-C", str(workspace)], input=archive, check=True)
    git(["init", "-q"], workspace)
    git(["add", "-A"], workspace)
    git(["commit", "-q", "-m", "parent"], workspace)
    diff = git(["diff", "--binary", f"{commit}^", commit], repo)
    git(["apply", "--index"], workspace, data=diff)


def line_ranges(text: str, pattern: re.Pattern) -> list[tuple[int, int]]:
    """1-based inclusive line ranges where pattern matches, with whitespace runs read as one space."""
    starts, flat = [], ""
    for line in text.split("\n"):
        starts.append(len(flat))
        flat += re.sub(r"\s+", " ", line).strip() + " "

    def line_at(offset: int) -> int:
        return bisect.bisect_right(starts, offset)

    return [(line_at(m.start()), line_at(max(m.end() - 1, m.start()))) for m in pattern.finditer(flat)]


def extract_findings(text: str) -> list[dict] | None:
    """The last ```json block of the reply as a list, or None when absent or invalid."""
    blocks = re.findall(r"```json\s*\n(.*?)```", text, re.S)
    if not blocks:
        return None
    try:
        value = json.loads(blocks[-1])
    except json.JSONDecodeError:
        return None
    return value if isinstance(value, list) else None


def split_location(location: str) -> tuple[str, int | None]:
    match = re.match(r"^\s*`?(.+?)(?::(\d+)(?:-\d+)?)?`?\s*$", location or "")
    if not match:
        return "", None
    path = match.group(1).removeprefix("./")
    return path, int(match.group(2)) if match.group(2) else None


def quoted(finding: dict, expectation: Expectation) -> bool:
    path, _ = split_location(str(finding.get("location", "")))
    quote = re.sub(r"\s+", " ", str(finding.get("quote", "")))
    return path in expectation.paths and bool(expectation.pattern.search(quote))


def located(finding: dict, expectation: Expectation, ranges: dict[str, list[tuple[int, int]]]) -> bool:
    path, line = split_location(str(finding.get("location", "")))
    return (path in expectation.paths and line is not None
            and any(start <= line <= end for start, end in ranges.get(path, [])))


def score(case: Case, findings: list[dict], files: dict[str, str]) -> dict:
    """Match findings by quoted text; a finding whose quote matches no labeled text matches by its line."""
    def ranges_for(expectation: Expectation) -> dict[str, list[tuple[int, int]]]:
        return {p: line_ranges(files.get(p, ""), expectation.pattern) for p in expectation.paths}

    expected = [(e, ranges_for(e)) for e in case.expect]
    rejected = [(e, ranges_for(e)) for e in case.reject]
    found = [False] * len(expected)
    true_findings = false_findings = 0
    unlabeled = []
    for finding in findings:
        by_quote = any(quoted(finding, e) for e, _ in expected + rejected)
        match = (lambda e, r: quoted(finding, e)) if by_quote else (lambda e, r: located(finding, e, r))
        hit = [i for i, (e, r) in enumerate(expected) if match(e, r)]
        if hit:
            true_findings += 1
            for i in hit:
                found[i] = True
        elif any(match(e, r) for e, r in rejected):
            false_findings += 1
        else:
            unlabeled.append(finding)
    major = [i for i, (e, _) in enumerate(expected) if not e.minor]
    return {
        "found": [{"pattern": e.pattern.pattern, "minor": e.minor, "found": found[i]} for i, (e, _) in enumerate(expected)],
        "major_recall": sum(found[i] for i in major) / len(major) if major else None,
        "true_findings": true_findings,
        "false_findings": false_findings,
        "unlabeled": unlabeled,
    }


def read_events(stdout: str) -> tuple[str, dict, str]:
    """Final assistant text, total usage and any error from NDJSON events."""
    text, usage, error = "", {}, ""
    for line in stdout.splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        if event.get("type") == "message_end" and event.get("role") == "assistant":
            text = event.get("text", "") or text
        elif event.get("type") == "agent_end":
            usage = event.get("usage", {}) or {}
            error = event.get("error", "") or ""
    return text, usage, error


def run_case(repo: Path, aice: str, case: Case, timeout: int, out: Path, run: int) -> dict:
    with tempfile.TemporaryDirectory(prefix=f"change-check-{case.id}-") as tmp:
        workspace = Path(tmp)
        prepare(repo, case.commit, workspace)
        files = {}
        for e in case.expect + case.reject:
            for p in e.paths:
                if p not in files and (workspace / p).is_file():
                    files[p] = (workspace / p).read_text(errors="replace")
        started = time.monotonic()
        try:
            process = subprocess.run([aice, "--print", "--output-format", "json", "--approve", PROMPT],
                                     cwd=workspace, capture_output=True, text=True, timeout=timeout)
            stdout, stderr, code = process.stdout, process.stderr, process.returncode
        except subprocess.TimeoutExpired as err:
            stdout = err.stdout.decode() if isinstance(err.stdout, bytes) else (err.stdout or "")
            stderr, code = "timeout", None
        seconds = time.monotonic() - started
    (out / f"{case.id}-{run}.ndjson").write_text(stdout)
    text, usage, error = read_events(stdout)
    findings = extract_findings(text)
    result = {"case": case.id, "commit": case.commit, "run": run, "exit_code": code, "seconds": round(seconds, 1),
              "total_tokens": usage.get("total_tokens"), "error": error or (stderr.strip()[-500:] if code else ""),
              "parsed": findings is not None}
    result.update(score(case, findings or [], files))
    return result


def summarize(results: list[dict]) -> dict:
    """Scores only completed runs; a run that failed or gave no finding list is counted, not scored."""
    failed = [r for r in results if r["error"] or not r["parsed"]]
    scored = [r for r in results if r not in failed]
    recalls = [r["major_recall"] for r in scored if r["major_recall"] is not None]
    true_count = sum(r["true_findings"] for r in scored)
    false_count = sum(r["false_findings"] for r in scored)
    tokens = [r["total_tokens"] for r in scored if r["total_tokens"]]
    return {
        "runs": len(results),
        "failed": [f"{r['case']}-{r['run']}" for r in failed],
        "major_recall": sum(recalls) / len(recalls) if recalls else None,
        "labeled_precision": true_count / (true_count + false_count) if true_count + false_count else None,
        "unlabeled_findings": sum(len(r["unlabeled"]) for r in scored),
        "mean_tokens": sum(tokens) / len(tokens) if tokens else None,
        "mean_seconds": sum(r["seconds"] for r in scored) / len(scored) if scored else None,
    }


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("--aice", required=True, help="path to the aice binary under test")
    parser.add_argument("--cases", type=Path, default=Path(__file__).with_name("cases.jsonl"))
    parser.add_argument("--runs", type=int, default=3)
    parser.add_argument("--filter", default="", help="regular expression over case ids")
    parser.add_argument("--set", choices=sorted(SETS), help="only cases of this set")
    parser.add_argument("--timeout", type=int, default=1800, help="seconds per run")
    parser.add_argument("--out", type=Path, default=Path(__file__).with_name("results"))
    args = parser.parse_args(argv)
    if os.environ.get("AICE_CHANGE_CHECK_EVAL") != "1":
        print("set AICE_CHANGE_CHECK_EVAL=1 to run; each run calls a paid model", file=sys.stderr)
        return 2
    repo = Path(git(["rev-parse", "--show-toplevel"], Path(__file__).parent).decode().strip())
    cases = [c for c in load_cases(args.cases)
             if re.search(args.filter, c.id) and (args.set is None or c.set == args.set)]
    stamp = time.strftime("%Y%m%d-%H%M%S")
    out = args.out / stamp
    out.mkdir(parents=True)
    model = {k: os.environ.get(k, "") for k in ("AICE_PROVIDER", "AICE_MODEL", "AICE_THINKING", "AICE_SUBAGENT_THINKING")}
    results = []
    for case in cases:
        for run in range(1, args.runs + 1):
            result = run_case(repo, args.aice, case, args.timeout, out, run)
            results.append(result)
            print(f"{case.id} run {run}: major recall {result['major_recall']}, "
                  f"unlabeled {len(result['unlabeled'])}, tokens {result['total_tokens']}, {result['seconds']}s",
                  file=sys.stderr)
            # Rewritten after every run so an interrupted run keeps its results.
            report = {"model": model, "summary": summarize(results), "results": results}
            (out / "report.json").write_text(json.dumps(report, indent=2, ensure_ascii=False))
    print(json.dumps(summarize(results), indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
