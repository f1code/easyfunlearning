import shutil
import subprocess
import sys
import tempfile
import tomllib
import unittest
from pathlib import Path

NAME = "easyfunlearning-reminder"
RULE = [
    ("Description", "easyfunlearning reminder: no focus"),
    ("wmclass", "com.f1code.easyfunlearning.reminder"),
    ("wmclassmatch", "1"),
    ("acceptfocus", "false"),
    ("acceptfocusrule", "2"),
]


class InstallTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        self.home, self.source, self.bin, self.log = (root / name for name in ("home", "source", "bin", "log"))
        for folder in self.home, self.source, self.bin:
            folder.mkdir()
        shutil.copy(Path(__file__).with_name("install.py"), self.source)
        (self.source / "reminder.py").write_text("reminder")
        (self.source / "logic.py").write_text("logic")
        # The script's folder is on sys.path; -S hides a real PySide6.
        (self.source / "PySide6").mkdir()
        self.fake("kwin_wayland", "echo kwin 6.8.4")
        self.fake("kreadconfig6", "echo")
        for command in "kwriteconfig6", "qdbus6", "systemctl":
            self.fake(command)

    def fake(self, name, body=""):
        path = self.bin / name
        path.write_text(
            f"#!/bin/sh\n{{ printf {name}; printf '\\t%s' \"$@\"; echo; }} >> '{self.log}'\n{body}\n")
        path.chmod(0o755)

    def install(self, *args, code=0, session="wayland"):
        self.log.write_text("")
        result = subprocess.run(
            [sys.executable, "-S", self.source / "install.py", *args], capture_output=True, text=True,
            env={"HOME": str(self.home), "PATH": str(self.bin), "XDG_SESSION_TYPE": session})
        self.assertEqual(result.returncode, code, result.stderr)
        self.calls = [tuple(line.split("\t")) for line in self.log.read_text().splitlines()]
        return result

    def config(self):
        return tomllib.loads((self.home / ".config/easyfunlearning/reminder.toml").read_text())

    def assertInstalled(self):
        app = self.home / ".local/share" / NAME
        self.assertEqual((app / "reminder.py").read_text(), "reminder")
        self.assertEqual((app / "logic.py").read_text(), "logic")
        unit = (self.home / f".config/systemd/user/{NAME}.service").read_text()
        self.assertIn(f"\nExecStart=/usr/bin/python3 -u %h/.local/share/{NAME}/reminder.py\n", unit)
        self.assertIn("\nWantedBy=graphical-session.target\n", unit)
        self.assertEqual(self.calls[-3:], [
            ("systemctl", "--user", "daemon-reload"),
            ("systemctl", "--user", "enable", NAME),
            ("systemctl", "--user", "restart", NAME),
        ])

    def test_writes_rule(self):
        result = self.install("--url", "http://mac:5000", "--screen", "HDMI-A-1")
        self.assertInstalled()
        self.assertEqual(self.config(), {"url": "http://mac:5000", "screen": "HDMI-A-1"})
        self.assertEqual(self.calls[1:-3], [
            ("kreadconfig6", "--file", "kwinrulesrc", "--group", "General", "--key", "rules"),
            *(("kwriteconfig6", "--file", "kwinrulesrc", "--group", NAME, "--key", key, value) for key, value in RULE),
            ("qdbus6", "org.kde.KWin", "/KWin", "reconfigure"),
        ])
        self.assertNotIn("System Settings", result.stdout)
        self.assertEqual(result.stderr, "")

    def test_prints_rule_steps(self):
        cases = {
            "old Plasma": lambda: self.fake("kwin_wayland", "echo kwin 6.7.5"),
            "rules list": lambda: (self.fake("kwin_wayland", "echo kwin 6.8.4"), self.fake("kreadconfig6", "echo 1")),
            "no KWin": lambda: ((self.bin / "kwin_wayland").unlink(), self.fake("kreadconfig6", "echo")),
        }
        for name, prepare in cases.items():
            with self.subTest(name):
                prepare()
                result = self.install()
                self.assertInstalled()
                self.assertNotIn("kwriteconfig6", [call[0] for call in self.calls])
                self.assertIn("System Settings", result.stdout)

    def test_not_wayland(self):
        self.assertIn("isn't wayland", self.install(session="x11").stderr)
        self.assertInstalled()

    def test_no_pyside6(self):
        (self.source / "PySide6").rmdir()
        self.assertIn("sudo pacman -S pyside6", self.install(code=1).stderr)
        self.assertEqual(list(self.home.iterdir()), [])
        self.assertEqual(self.calls, [])

    def test_command_fails(self):
        self.fake("systemctl", "echo no bus >&2; exit 1")
        self.assertIn("no bus", self.install(code=1).stderr)
        self.assertEqual(self.calls[-1], ("systemctl", "--user", "daemon-reload"))

    def test_command_missing(self):
        (self.bin / "systemctl").unlink()
        self.assertRegex(self.install(code=1).stderr, r"\Asystemctl: ")

    def test_second_run(self):
        self.install("--screen", "DP-1")
        self.install("--screen", 'My "second" screen')
        self.assertInstalled()
        self.assertEqual(self.config()["screen"], 'My "second" screen')
        self.install()
        self.assertEqual(self.config(), {"url": "https://easyfunlearning.f1code.com"})
