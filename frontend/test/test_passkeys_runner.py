"""Exercise the passkey runner using only isolated synthetic executables."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]


class PasskeyRunnerTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.tmp = self.root / "tmp"
        self.tmp.mkdir()
        self.frontend = self.root / "frontend"
        (self.frontend / "test").mkdir(parents=True)
        (self.root / "backend").mkdir()
        shutil.copyfile(ROOT / "frontend/test/run-passkeys.sh", self.frontend / "test/run-passkeys.sh")
        self.env = {**os.environ, "PATH": f"{self.bin}:{os.environ['PATH']}",
                    "TMPDIR": str(self.tmp), "FIXTURE": str(self.root),
                    "TEST_SHUTDOWN_API_SERVER": "true", "HOMEBOX_TEST_PORT": "19045"}
        self.command("openssl", "printf 'synthetic-pepper\\n'\n")
        self.command("go", '''[ "$1" = build ] && [ "$2" = -o ] || exit 91
printf '%s\\n' "$3" > "$FIXTURE/binary"
[ "${FIXTURE_FAILURE:-}" != build ] || exit 42
cat > "$3" <<'EOF'
#!/bin/sh
set -eu
printf '%s\\n' "$$" > "$FIXTURE/server-pid"
printf '%s\\n' "$HBOX_DATABASE_SQLITE_PATH" "$HBOX_STORAGE_CONN_STRING" "$HBOX_AUTH_PASSKEYS_RP_ORIGINS" > "$FIXTURE/server-env"
[ "${FIXTURE_FAILURE:-}" != startup ] || exit 43
trap 'exit 0' TERM
while :; do sleep 0.05; done
EOF
chmod +x "$3"
''')
        self.command("curl", '''if [ "${FIXTURE_FAILURE:-}" = occupied ]; then exit 0; fi
[ -f "$FIXTURE/server-pid" ] && [ "${FIXTURE_FAILURE:-}" != startup ]
''')
        self.command("pnpm", '''[ -z "${TEST_SHUTDOWN_API_SERVER+x}" ] || exit 97
[ "$E2E_PASSKEYS" = true ] && [ "$E2E_BASE_URL" = http://localhost:19045 ] || exit 98
printf '%s\\n' "$@" > "$FIXTURE/playwright-args"
[ "${FIXTURE_FAILURE:-}" != test ] || exit 44
''')
        # The runner may only stop the fixture PID it started. This unrelated
        # process deliberately has a matching legacy executable name.
        unrelated = self.root / "homebox-passkeys-e2e"
        unrelated.write_text("#!/bin/sh\nwhile :; do sleep 0.05; done\n")
        unrelated.chmod(0o755)
        self.unrelated = subprocess.Popen([str(unrelated)])
        self.addCleanup(self.stop_unrelated)

    def stop_unrelated(self):
        if self.unrelated.poll() is None:
            self.unrelated.terminate()
        self.unrelated.wait(timeout=5)

    def command(self, name, body):
        path = self.bin / name
        path.write_text("#!/bin/sh\nset -eu\n" + body)
        path.chmod(0o755)

    def run_fixture(self, failure, expected):
        result = subprocess.run(["sh", "./test/run-passkeys.sh", "--retries=0"],
                                cwd=self.frontend, env={**self.env, "FIXTURE_FAILURE": failure},
                                capture_output=True, text=True, timeout=15)
        self.assertEqual(result.returncode, expected, result.stderr)
        self.assertEqual(list(self.tmp.iterdir()), [])
        self.assertIsNone(self.unrelated.poll(), "unrelated matching server was stopped")
        if (self.root / "server-pid").exists():
            pid = int((self.root / "server-pid").read_text())
            with self.assertRaises(ProcessLookupError):
                os.kill(pid, 0)
            data, storage, origin = (self.root / "server-env").read_text().splitlines()
            self.assertTrue(data.startswith(str(self.tmp) + "/homebox-passkeys."))
            self.assertTrue(storage.startswith("file://" + str(self.tmp) + "/homebox-passkeys."))
            self.assertEqual(origin, "http://localhost:19045")

    def test_dependency_order(self):
        task = (ROOT / "Taskfile.yml").read_text().split("  test:e2e:passkeys:\n", 1)[1].split("\n  pr:", 1)[0]
        self.assertLess(task.index("pnpm install --frozen-lockfile"), task.index("pnpm exec playwright install chromium"))
        self.assertIn("ptouch:build", task)
        self.assertIn("mcp-apps:build", task)
        self.assertNotIn("pkill", task)

    def test_success(self):
        self.run_fixture("", 0)
        self.assertIn("--retries=0", (self.root / "playwright-args").read_text())

    def test_build_failure(self):
        self.run_fixture("build", 42)
        self.assertFalse((self.root / "server-pid").exists())

    def test_startup_failure(self):
        self.run_fixture("startup", 1)
        self.assertFalse((self.root / "playwright-args").exists())

    def test_test_failure(self):
        self.run_fixture("test", 44)

    def test_occupied_port(self):
        self.run_fixture("occupied", 1)
        self.assertFalse((self.root / "binary").exists())


if __name__ == "__main__":
    unittest.main()
