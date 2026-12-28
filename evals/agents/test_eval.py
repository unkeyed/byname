"""Offline contracts plus optional probes against installed tools."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from run import CASES, ROOT, grade, run


class Contracts(unittest.TestCase):
    def test_live_scoring(self):
        def fake_cli(command, cwd, **kwargs):
            self.assertEqual(command[0], "claude")
            self.assertIn("--strict-mcp-config", command)
            (cwd / "ready").touch()
            (cwd / "trace.json").write_text(json.dumps(["make_web"]))
            return subprocess.CompletedProcess(command, 0, stdout='{"result": "ok"}')

        with patch("run.subprocess.run", side_effect=fake_cli):
            self.assertEqual(run(("web", "candidate", 1, "sonnet", None))["status"], "pass")

    def test_tool_isolation(self):
        for profile in ("baseline", "candidate"):
            with tempfile.TemporaryDirectory() as directory:
                requests = [{"id": 1, "method": "tools/list"},
                            {"id": 2, "method": "tools/call", "params": {"name": "version"}},
                            {"id": 3, "method": "tools/call", "params": {"name": "test_with_db"}}]
                result = subprocess.run(
                    [sys.executable, str(ROOT / "evals/agents/run.py"), "--serve", "postgres", profile],
                    input="".join(json.dumps(r) + "\n" for r in requests), text=True,
                    cwd=directory, capture_output=True, check=True)
                listing, _, end = map(json.loads, result.stdout.splitlines())
                names = {tool["name"] for tool in listing["result"]["tools"]}
                self.assertEqual("test_with_db" in names, profile == "candidate")
                self.assertEqual(end["result"]["content"][0]["text"].startswith("done"),
                                 profile == "candidate")

    def test_paths(self):
        for name, case in CASES.items():
            with self.subTest(name=name):
                self.assertTrue(case["paths"])
                for path in case["paths"]:
                    self.assertTrue(path)
                    available = case["actions"] | case.get("candidate_actions", {})
                    self.assertLessEqual(set(path), available.keys())
                    for length in range(1, len(path)):
                        self.assertNotEqual(grade(case, path[:length]), "done")
                    self.assertEqual(grade(case, path), "done")
                    self.assertNotEqual(grade(case, path + ["unexpected"]), "done")
                self.assertLessEqual(set(case["observed"]), case["actions"].keys())
                self.assertNotEqual(grade(case, case["observed"]), "done")

    def test_worktree(self):
        case = CASES["worktree"]
        self.assertIn("not checked out", grade(case, ["inventory", "create"]))
        self.assertIn("fix-ui", grade(case, ["inventory", "attach", "inventory"]))

    def test_paths_in_checkout(self):
        self.assertFalse((ROOT / "web/src/pages/QuestionDrawer.tsx").exists())
        self.assertTrue((ROOT / CASES["paths"]["results"]["search"]).is_file())

    @unittest.skipUnless(shutil.which("zsh"), "install zsh to probe empty globs")
    def test_glob(self):
        with tempfile.TemporaryDirectory() as directory:
            Path(directory, ".visual-check").mkdir()
            for action in ("ls", "find"):
                commands = {"ls": "ls .visual-check/live*.png 2>/dev/null",
                            "find": "find .visual-check -maxdepth 1 -type f -name 'live*.png'"}
                self.assertEqual(commands[action], CASES["screenshots"]["actions"][action])
                proc = subprocess.run(["zsh", "-fc", commands[action]], cwd=directory,
                                      capture_output=True, text=True)
                if action == "ls":
                    self.assertNotEqual(proc.returncode, 0)
                    self.assertIn("no matches found", proc.stderr)
                else:
                    self.assertEqual(proc.returncode, 0)
                    self.assertEqual(proc.stdout, "")

    @unittest.skipUnless(os.getenv("BOAT_GUARD"), "set BOAT_GUARD to a trusted hook copy")
    def test_actual_guard(self):
        web = " && ".join(["cd web", "npm ci", "npm run build"])
        setup = "; ".join(["go version", "docker compose up -d --wait db", "node --version", "pwd"])
        for payload, code in [(web, 2), (setup, 2), ("make web", 0), ("make test-with-db", 0)]:
            command = f"sbx exec -- '{payload}'"
            proc = subprocess.run([sys.executable, os.environ["BOAT_GUARD"]],
                                  input=json.dumps({"tool_input": {"command": command}}),
                                  env=dict(os.environ, T3CODE_PROJECT_ROOT=str(ROOT)),
                                  capture_output=True, text=True)
            self.assertEqual(proc.returncode, code, command)
            if code:
                self.assertIn("Blocked:", proc.stderr)


if __name__ == "__main__":
    unittest.main()
