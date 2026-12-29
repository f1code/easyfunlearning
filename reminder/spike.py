"""Focus spike (docs/SPEC.md section 10, step 0): show a popup without taking keyboard focus."""

import argparse
import os
import re
import shutil
import signal
import subprocess
import sys
import time

import PySide6
from PySide6.QtCore import QTimer, QUrl, qVersion
from PySide6.QtGui import QDesktopServices, QGuiApplication
from PySide6.QtQml import QQmlApplicationEngine

APP_ID = "com.f1code.easyfunlearning.reminder"
RULE_GROUP = "easyfunlearning-reminder"
TITLE = "Time for some learning"

LAYERSHELL_IMPORT = "import org.kde.layershell as LayerShell"
LAYERSHELL_PROPERTIES = """
    LayerShell.Window.anchors: LayerShell.Window.AnchorTop | LayerShell.Window.AnchorBottom
                               | LayerShell.Window.AnchorLeft | LayerShell.Window.AnchorRight
    LayerShell.Window.exclusionZone: -1
    LayerShell.Window.layer: LayerShell.Window.LayerOverlay
    LayerShell.Window.keyboardInteractivity: LayerShell.Window.KeyboardInteractivityNone
"""

# Basic style: KDE's own style needs QApplication.
QML = """
import QtQuick
import QtQuick.Controls.Basic
%(imports)s

Window {
    signal start()
    signal snooze()

    title: "%(title)s"
    color: "#f4efe6"
    %(properties)s

    Column {
        anchors.centerIn: parent
        spacing: 40

        Text {
            anchors.horizontalCenter: parent.horizontalCenter
            text: "%(title)s"
            font.pixelSize: 64
        }
        Row {
            anchors.horizontalCenter: parent.horizontalCenter
            spacing: 40
            Button { text: "Start"; font.pixelSize: 32; padding: 24; onClicked: start() }
            Button { text: "5 more minutes"; font.pixelSize: 32; padding: 24; onClicked: snooze() }
        }
    }
}
"""


def parse_args():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--route", choices=["rule", "layershell", "notify"])
    parser.add_argument("--screen", metavar="NAME", help="output name, e.g. HDMI-A-1")
    parser.add_argument("--list-screens", action="store_true")
    parser.add_argument("--delay", type=float, default=10, metavar="SECONDS", help="time to get back into the game")
    parser.add_argument("--quit-after", type=float, metavar="SECONDS")
    parser.add_argument("--url", default="https://example.com")
    args = parser.parse_args()
    if not args.list_screens:
        if not args.route:
            parser.error("--route or --list-screens is required")
        if args.route != "notify" and not args.screen:
            parser.error(f"--route {args.route} needs --screen")
    return args


def kwin_version():
    try:
        output = subprocess.run(["kwin_wayland", "--version"], capture_output=True, text=True).stdout
    except OSError:
        return None
    match = re.search(r"\d+\.\d+\.\d+", output)
    return match and match.group()


def print_rule(version):
    print("\nThis route needs a KWin rule. If it isn't there yet: Ctrl+C, add it, start again.")
    if version and tuple(map(int, version.split(".")[:2])) >= (6, 8):
        # Never write [General] rules=: KWin 6.8 then deletes every group that list omits.
        for key, value in {
            "Description": "easyfunlearning reminder: no focus",
            "wmclass": APP_ID,
            "wmclassmatch": "1",
            "acceptfocus": "false",
            "acceptfocusrule": "2",
        }.items():
            print(f"  kwriteconfig6 --file kwinrulesrc --group {RULE_GROUP} --key {key} '{value}'")
        print("  qdbus6 org.kde.KWin /KWin reconfigure")
    else:
        print("  System Settings > Window Management > Window Rules > Add New")
        print(f"  Window class (application): Exact Match, {APP_ID}")
        print("  Add Property > Accept focus: Force, No")
        print("  Apply")
    print()


def open_url(url):
    print(f"Start: opening {url}, accepted: {QDesktopServices.openUrl(QUrl(url))}")


def run_notify(args):
    if not shutil.which("notify-send"):
        sys.exit("notify-send not found: sudo pacman -S libnotify")
    time.sleep(args.delay)
    command = ["notify-send", "-u", "critical", "-A", "start=Start", "-A", "snooze=5 more minutes", TITLE]
    try:
        result = subprocess.run(command, stdout=subprocess.PIPE, text=True, timeout=args.quit_after)
    except subprocess.TimeoutExpired:
        print("No answer before --quit-after")
        return 0
    if result.returncode:
        return result.returncode
    action = result.stdout.strip()
    if action == "start":
        open_url(args.url)
    else:
        print("5 more minutes" if action == "snooze" else "Dismissed")
    return 0


def run_window(app, args, screen):
    layershell = args.route == "layershell"
    engine = QQmlApplicationEngine()
    engine.loadData((QML % {
        "imports": LAYERSHELL_IMPORT if layershell else "",
        "properties": LAYERSHELL_PROPERTIES if layershell else "",
        "title": TITLE,
    }).encode())
    if not engine.rootObjects():
        hint = " Missing module? sudo pacman -S layer-shell-qt" if layershell else ""
        sys.exit(f"The window failed to load, see above.{hint}")
    window = engine.rootObjects()[0]

    def start():
        open_url(args.url)
        # A focused window opens the URL asynchronously and must outlive that request.
        QTimer.singleShot(500, window.close)

    def snooze():
        print("5 more minutes")
        window.close()

    def on_active():
        if window.isActive():
            print("FOCUS: the popup became active")

    window.start.connect(start)
    window.snooze.connect(snooze)
    window.activeChanged.connect(on_active)

    time.sleep(args.delay)
    # Qt derives the screen from the geometry on create, so setScreen() alone isn't enough.
    window.setScreen(screen)
    window.setGeometry(screen.geometry())
    if layershell:
        window.show()
    else:
        window.showFullScreen()
    QTimer.singleShot(500, lambda: print(f"Shown on {window.screen().name()}, active: {window.isActive()}"))
    if args.quit_after is not None:
        QTimer.singleShot(int(args.quit_after * 1000), app.quit)
    return app.exec()


def main():
    args = parse_args()
    signal.signal(signal.SIGINT, signal.SIG_DFL)  # Qt's event loop blocks Python's Ctrl+C handler
    app = QGuiApplication(sys.argv[:1])
    app.setDesktopFileName(APP_ID)

    version = kwin_version()
    print(f"Plasma (KWin) {version or 'unknown'}, Qt {qVersion()}, PySide6 {PySide6.__version__}")
    if os.environ.get("XDG_SESSION_TYPE") != "wayland":
        print("Warning: this session isn't wayland", file=sys.stderr)

    screens = {screen.name(): screen for screen in app.screens()}
    if args.list_screens:
        for name, screen in screens.items():
            size = screen.geometry()
            print(f"{name}: {size.width()}x{size.height()} at {size.x()},{size.y()}")
        return 0
    if args.route == "notify":
        return run_notify(args)
    if args.screen not in screens:
        sys.exit(f"Unknown screen {args.screen}. Available: {', '.join(screens)}")
    if args.route == "rule":
        print_rule(version)
    return run_window(app, args, screens[args.screen])


if __name__ == "__main__":
    sys.exit(main())
