"""Exercise the actual classification step using only synthetic local Git trees."""

import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import textwrap
import unittest


ROOT = Path(__file__).resolve().parents[2]
WORKFLOW = ROOT / ".github/workflows/pull-requests.yaml"
CLASSIFIER = ROOT / ".github/scripts/ci-profile.sh"


def git(cwd, *args):
    return subprocess.check_output(["git", *args], cwd=cwd, text=True, stderr=subprocess.PIPE).strip()


class ProfileTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.scratch = Path(scratch.name)
        self.repo = self.scratch / "fixture"
        self.repo.mkdir()
        git(self.repo, "init", "-b", "main")
        git(self.repo, "config", "user.name", "CI fixture")
        git(self.repo, "config", "user.email", "fixture@example.invalid")
        git(self.repo, "config", "commit.gpgsign", "false")
        self.write(".github/scripts/ci-profile.sh", CLASSIFIER.read_text())
        self.base = self.commit()
        # Exercise the actual run block rather than duplicating the trust logic.
        contents = WORKFLOW.read_text()
        self.change_job = contents.split("  changes:\n", 1)[1].split("\n  workflow-tests:", 1)[0]
        self.base_checkout = "ref: ${{ github.event.pull_request.base.sha }}" in self.change_job
        match = re.search(r"        run: \|\n((?:          [^\n]*\n)+)", self.change_job)
        self.assertIsNotNone(match, "classifier run block missing")
        self.classify = textwrap.dedent(match.group(1))

    def write(self, path, contents="fixture\n"):
        file = self.repo / path
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_text(contents)

    def commit(self):
        git(self.repo, "add", ".")
        git(self.repo, "commit", "-m", "fixture")
        return git(self.repo, "rev-parse", "HEAD")

    def candidate(self, changes):
        git(self.repo, "checkout", "--detach", self.base)
        for path, contents in changes.items():
            self.write(path, contents)
        return self.commit()

    def run_profile(self, head, checkout=None):
        git(self.repo, "checkout", "--detach", checkout or (self.base if self.base_checkout else head))
        output = self.scratch / "output"
        summary = self.scratch / "summary"
        output.unlink(missing_ok=True)
        env = {
            **os.environ,
            "BASE": self.base,
            "HEAD": head,
            "PR_NUMBER": "1",
            "GITHUB_OUTPUT": str(output),
            "GITHUB_STEP_SUMMARY": str(summary),
        }
        subprocess.run(["bash", "-c", self.classify], cwd=self.repo, env=env, check=True, capture_output=True)
        self.assertEqual(git(self.repo, "rev-parse", "HEAD"), checkout or (self.base if self.base_checkout else head))
        return output.read_text().strip()

    def test_profile_paths(self):
        for path, expected in (
            ("docs/src/content/docs/example.md", "docs"),
            ("frontend/example.ts", "frontend"),
            ("frontend/components/LabelTemplate/starters.json", "full"),
            ("backend/example.go", "full"),
            (".github/workflows/test.yml", "full"),
        ):
            with self.subTest(path=path):
                head = self.candidate({path: "fixture\n"})
                self.assertEqual(self.run_profile(head), "profile=" + expected)

    def test_classifier_change_cannot_choose_reduced_profile(self):
        head = self.candidate({
            ".github/scripts/ci-profile.sh": "#!/bin/bash\nprintf 'docs\\n'\n",
            "backend/example.go": "package fixture\n",
        })
        self.assertEqual(self.run_profile(head), "profile=full")

    def test_wrong_worktree_or_missing_head_fails_to_full(self):
        head = self.candidate({"docs/src/content/docs/example.md": "fixture\n"})
        self.assertEqual(self.run_profile(head, checkout=head), "profile=full")
        # A local, absent remote also exercises the failed-fetch fallback.
        self.assertEqual(self.run_profile("0" * 40), "profile=full")

    def test_fetches_fork_head_as_objects_without_checkout(self):
        head = self.candidate({"frontend/example.ts": "fixture\n"})
        git(self.repo, "update-ref", "refs/pull/1/head", head)
        source = self.repo
        clone = self.scratch / "base-only"
        git(self.scratch, "clone", "--no-local", "--single-branch", "--branch", "main", str(source), str(clone))
        self.repo = clone
        self.assertNotEqual(
            subprocess.run(["git", "cat-file", "-e", head + "^{commit}"], cwd=clone, capture_output=True).returncode,
            0,
        )
        # If the ref moved while fetching, do not classify the replacement
        # head instead of the immutable event SHA.
        self.assertEqual(self.run_profile("0" * 40), "profile=full")
        self.assertEqual(self.run_profile(head), "profile=frontend")
        self.assertEqual(git(clone, "rev-parse", "HEAD"), self.base)

    def test_gate_requires_all_full_profile_jobs(self):
        workflow = WORKFLOW.read_text()
        gate_job = workflow.split("\n  gate:\n", 1)[1]
        match = re.search(r"        run: \|\n((?:          [^\n]*\n)+)", gate_job)
        self.assertIsNotNone(match, "gate run block missing")
        gate = textwrap.dedent(match.group(1))
        jobs = (
            "changes", "workflow-tests", "wasm", "frontend-assets", "mcp-apps", "api-amd64", "api-arm64",
            "backend-tests", "frontend-tests", "integration-tests", "e2e-tests", "enrichment", "docker-amd64", "docker-arm64",
        )
        frontend_skips = {"workflow-tests", "api-arm64", "backend-tests", "docker-amd64", "docker-arm64"}

        def result(profile, overrides=None):
            expected = {
                job: {"result": "skipped" if (profile == "docs" and job != "changes") or
                      (profile == "frontend" and job in frontend_skips) else "success"}
                for job in jobs
            }
            expected.update(overrides or {})
            return subprocess.run(
                ["bash", "-c", gate], env={**os.environ, "PROFILE": profile, "RESULTS": json.dumps(expected)},
                capture_output=True,
            ).returncode

        for profile in ("docs", "frontend", "full"):
            with self.subTest(profile=profile):
                self.assertEqual(result(profile), 0)
        self.assertNotEqual(result("full", {"backend-tests": {"result": "skipped"}}), 0)
        self.assertNotEqual(result("full", {"workflow-tests": {"result": "failure"}}), 0)
        self.assertNotEqual(result("full", {"changes": {"result": "failure"}}), 0)

    def test_unrecognized_classifier_result_fails_to_full(self):
        self.write(".github/scripts/ci-profile.sh", "printf 'unexpected\\n'\n")
        self.base = self.commit()
        head = self.candidate({"docs/src/content/docs/example.md": "fixture\n"})
        self.assertEqual(self.run_profile(head), "profile=full")

    def test_read_only_classifier_and_gate(self):
        self.assertTrue(self.base_checkout)
        self.assertIn("permissions:\n      contents: read\n", self.change_job)
        self.assertIn("persist-credentials: false", self.change_job)
        self.assertRegex(WORKFLOW.read_text(), r"  gate:\n(?:    [^\n]+\n)*    permissions: \{\}")


if __name__ == "__main__":
    unittest.main()
