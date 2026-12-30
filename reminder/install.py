"""Install the reminder for the current user (docs/SPEC.md section 8)."""

import argparse
import importlib.util
import json
import os
import re
import shutil
import subprocess
import sys
import tomllib
from pathlib import Path

NAME = "easyfunlearning-reminder"
APP_ID = "com.f1code.easyfunlearning.reminder"
RULE = {
    "Description": "easyfunlearning reminder: no focus",
    "wmclass": APP_ID,
    "wmclassmatch": "1",
    "acceptfocus": "false",
    "acceptfocusrule": "2",
}
# -u: print lines reach the journal at once.
UNIT = f"""\
[Unit]
Description=easyfunlearning reminder
PartOf=graphical-session.target
After=graphical-session.target

[Service]
ExecStart=/usr/bin/python3 -u %h/.local/share/{NAME}/reminder.py
Restart=on-failure
RestartSec=30
TimeoutStopSec=5

[Install]
WantedBy=graphical-session.target
"""


def run(*command):
    try:
        result = subprocess.run(command, capture_output=True, text=True)
    except OSError as error:
        sys.exit(f"{command[0]}: {error}")
    if result.returncode:
        sys.exit(f"{' '.join(command)} failed:\n{result.stdout}{result.stderr}")
    return result.stdout


def kwin_version():
    try:
        output = subprocess.run(["kwin_wayland", "--version"], capture_output=True, text=True).stdout
    except OSError:
        return ()
    match = re.search(r"(\d+)\.(\d+)\.\d+", output)
    return tuple(map(int, match.groups())) if match else ()


def install_rule():
    # Never write [General] rules=: Plasma 6.8 then deletes every group that list omits.
    if kwin_version() >= (6, 8) and not run(
        "kreadconfig6", "--file", "kwinrulesrc", "--group", "General", "--key", "rules"
    ).strip():
        for key, value in RULE.items():
            run("kwriteconfig6", "--file", "kwinrulesrc", "--group", NAME, "--key", key, value)
        run("qdbus6", "org.kde.KWin", "/KWin", "reconfigure")
        print("KWin rule: written")
    else:
        print("KWin rule: add it by hand, if it isn't there yet:")
        print("  System Settings > Window Management > Window Rules > Add New")
        print(f"  Window class (application): Exact Match, {APP_ID}")
        print("  Add Property > Accept focus: Force, No")
        print("  Apply")


def choose_screen(config):
    try:
        screen = tomllib.loads(config.read_text()).get("screen")
    except (OSError, ValueError):
        screen = None
    if screen and isinstance(screen, str):
        print(f"Monitor: {screen}, as before. To change it: --screen NAME")
        return screen

    screens = run(sys.executable, str(Path(__file__).with_name("reminder.py")), "--list-screens").splitlines()
    if len(screens) < 2:
        return None
    choices = {str(number): line for number, line in enumerate(screens, 1)}
    print("Monitors:")
    for number, line in choices.items():
        print(f"  {number}. {line}")
    try:
        while (answer := input(f"Which one shows the popup? 1-{len(screens)}: ").strip()) not in choices:
            pass
    except (EOFError, KeyboardInterrupt):
        sys.exit("\nNo monitor chosen. Pass --screen NAME")
    return choices[answer].rpartition(": ")[0]


def write(path, text):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default="https://easyfunlearning.f1code.com")
    parser.add_argument("--screen", metavar="NAME", help="output name, e.g. HDMI-A-1; default: keep the current one, else ask")
    args = parser.parse_args()

    if not importlib.util.find_spec("PySide6"):
        sys.exit("PySide6 not found: sudo pacman -S pyside6")
    print("PySide6: found")
    if os.environ.get("XDG_SESSION_TYPE") != "wayland":
        print("Warning: this session isn't wayland", file=sys.stderr)

    config = Path.home() / ".config/easyfunlearning/reminder.toml"
    screen = args.screen or choose_screen(config)

    app = Path.home() / ".local/share" / NAME
    app.mkdir(parents=True, exist_ok=True)
    for file in "reminder.py", "logic.py":
        shutil.copy(Path(__file__).with_name(file), app)
    print(f"App: {app}")

    # A JSON string is a valid TOML string.
    lines = [f"url = {json.dumps(args.url)}\n"]
    if screen:
        lines.append(f"screen = {json.dumps(screen)}\n")
    write(config, "".join(lines))
    print(f"Config: {config}")

    install_rule()

    write(Path.home() / f".config/systemd/user/{NAME}.service", UNIT)
    run("systemctl", "--user", "daemon-reload")
    run("systemctl", "--user", "enable", NAME)
    run("systemctl", "--user", "restart", NAME)
    print(f"Service: {NAME} started")

    print(f"Next: python {app}/reminder.py --test")
    print(f"Log: journalctl --user -u {NAME}")


if __name__ == "__main__":
    main()
