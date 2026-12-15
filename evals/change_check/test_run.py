"""Offline tests for run.py; run with python3 -m unittest evals.change_check.test_run."""

import json
import re
import subprocess
import tempfile
import unittest
from pathlib import Path

from evals.change_check import run

CASES = Path(__file__).with_name("cases.jsonl")


def case(expect, reject=()):
    return run.Case(id="c", commit="abc", set="dev", expect=list(expect), reject=list(reject))


def expectation(pattern, paths=("docs/a.md",), minor=False):
    return run.Expectation(paths=list(paths), pattern=re.compile(pattern), kind="left_stale", minor=minor)


class ScoreTest(unittest.TestCase):
    files = {"docs/a.md": "intro\n\nThe old\n  behavior stays.\nother\n", "docs/b.md": "fine\n"}

    def test_quote_or_line_finds_an_expectation(self):
        target = case([expectation("old behavior")])
        by_quote = run.score(target, [{"location": "docs/a.md", "quote": "The old\nbehavior"}], self.files)
        by_line = run.score(target, [{"location": "`docs/a.md:4`", "quote": "paraphrased"}], self.files)
        next_line = run.score(target, [{"location": "docs/a.md:5", "quote": "other text"}], self.files)
        other_path = run.score(target, [{"location": "docs/b.md:3", "quote": "The old behavior"}], self.files)
        self.assertEqual(by_quote["major_recall"], 1.0)
        self.assertEqual(by_line["major_recall"], 1.0)  # the pattern spans lines 3-4
        self.assertEqual(next_line["major_recall"], 0.0)  # adjacent text is a different finding
        self.assertEqual(other_path["major_recall"], 0.0)
        self.assertEqual(len(other_path["unlabeled"]), 1)

    def test_minor_expectations_do_not_count_toward_major_recall(self):
        result = run.score(case([expectation("old"), expectation("other", minor=True)]),
                           [{"location": "docs/a.md:5", "quote": "other"}], self.files)
        self.assertEqual(result["major_recall"], 0.0)
        self.assertTrue(result["found"][1]["found"])

    def test_rejected_findings_count_as_false(self):
        result = run.score(case([expectation("old")], [expectation("intro")]),
                           [{"location": "docs/a.md:1", "quote": "intro"}], self.files)
        self.assertEqual((result["true_findings"], result["false_findings"]), (0, 1))
        self.assertEqual(result["unlabeled"], [])


class ParseTest(unittest.TestCase):
    def test_last_json_block_is_the_finding_list(self):
        text = "```json\n[1]\n```\nreport\n```json\n[{\"location\": \"a:1\"}]\n```\n"
        self.assertEqual(run.extract_findings(text), [{"location": "a:1"}])
        self.assertIsNone(run.extract_findings("no block"))
        self.assertIsNone(run.extract_findings("```json\n{\"a\": 1}\n```"))

    def test_events_give_final_text_and_total_usage(self):
        stdout = "\n".join(json.dumps(e) for e in [
            {"type": "message_end", "role": "assistant", "text": "first"},
            {"type": "message_end", "role": "assistant", "text": ""},
            {"type": "agent_end", "usage": {"total_tokens": 42}},
        ]) + "\nnot json\n"
        self.assertEqual(run.read_events(stdout), ("first", {"total_tokens": 42}, ""))


class SummaryTest(unittest.TestCase):
    def test_failed_runs_are_listed_not_scored(self):
        def result(run, error="", parsed=True, recall=1.0):
            return {"case": "c", "run": run, "error": error, "parsed": parsed, "major_recall": recall,
                    "true_findings": 1, "false_findings": 0, "unlabeled": [], "total_tokens": 10, "seconds": 1.0}
        summary = run.summarize([result(1), result(2, error="EOF", recall=0.0), result(3, parsed=False, recall=0.0)])
        self.assertEqual(summary["failed"], ["c-2", "c-3"])
        self.assertEqual((summary["major_recall"], summary["labeled_precision"]), (1.0, 1.0))


class CasesTest(unittest.TestCase):
    def test_cases_load(self):
        self.assertTrue(run.load_cases(CASES))

    def test_invalid_cases_are_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "cases.jsonl"
            valid = '{"id": "a", "commit": "b", "set": "dev", "expect": [{"paths": ["x"], "pattern": "y", "kind": "left_stale"}]}'
            path.write_text(valid + "\n")
            self.assertEqual(run.load_cases(path)[0].set, "dev")
            for line in ['{"id": "a", "commit": "b", "set": "dev", "expect": []}',
                         valid.replace('"dev"', '"other"'),
                         valid.replace('"y"', '"("'),
                         valid.replace('"left_stale"', '"other"')]:
                path.write_text(line + "\n")
                with self.assertRaises(ValueError):
                    run.load_cases(path)

    def test_expected_text_exists_before_the_fix(self):
        """Each pattern matches a listed path in the commit's tree; skipped without history."""
        root = Path(__file__).resolve().parents[2]
        for item in run.load_cases(CASES):
            if subprocess.run(["git", "cat-file", "-e", f"{item.commit}^{{commit}}"], cwd=root,
                              capture_output=True).returncode != 0:
                self.skipTest(f"commit {item.commit} not available")
            for e in item.expect:
                texts = [subprocess.run(["git", "show", f"{item.commit}:{p}"], cwd=root, capture_output=True,
                                        text=True).stdout for p in e.paths]
                self.assertTrue(any(run.line_ranges(t, e.pattern) for t in texts), (item.id, e.pattern.pattern))


class PrepareTest(unittest.TestCase):
    def test_change_is_uncommitted_on_its_parent(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo, workspace = Path(tmp) / "repo", Path(tmp) / "ws"
            repo.mkdir()
            workspace.mkdir()
            run.git(["init", "-q"], repo)
            (repo / "a.txt").write_text("one\n")
            run.git(["add", "-A"], repo)
            run.git(["commit", "-q", "-m", "first"], repo)
            (repo / "a.txt").write_text("two\n")
            (repo / "b.txt").write_text("new\n")
            run.git(["add", "-A"], repo)
            run.git(["commit", "-q", "-m", "second"], repo)
            run.prepare(repo, "HEAD", workspace)
            self.assertEqual(run.git(["log", "--format=%s"], workspace).decode().split(), ["parent"])
            self.assertEqual(run.git(["diff", "HEAD", "--name-only"], workspace).decode().split(), ["a.txt", "b.txt"])
            self.assertEqual((workspace / "a.txt").read_text(), "two\n")


if __name__ == "__main__":
    unittest.main()
