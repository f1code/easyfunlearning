"""Ask the server every minute and show the check-in popup (docs/SPEC.md section 8)."""

import argparse
import json
import signal
import sys
import time
import tomllib
from pathlib import Path

from PySide6.QtCore import QRect, Qt, QTimer, QUrl
from PySide6.QtGui import QDesktopServices, QGuiApplication
from PySide6.QtNetwork import QNetworkAccessManager, QNetworkRequest
from PySide6.QtQml import QQmlApplicationEngine

from logic import Reminder

APP_ID = "com.f1code.easyfunlearning.reminder"  # the KWin rule matches it
POLL_MS = 60_000
TIMEOUT_MS = 10_000

# Basic style: KDE's own style needs QApplication.
QML = """
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts

Window {
    id: root

    property string heading
    property var entries: []
    property var rest: []
    property string startLabel
    property string snoozeLabel
    signal start()
    signal snooze()

    // The mockup is 1280x760; u is one of its pixels.
    readonly property real u: Math.max(0.1, Math.min(width / 1280, height / 760))
    readonly property bool single: entries.length === 1
    // Five fit at full size; more shrink to fit.
    readonly property real v: u * Math.min(1, 5 / Math.max(1, rows))
    // Each further line of a detail, at least 100 characters, takes a third of an entry.
    readonly property real rows: entries.reduce((n, e) => n + 1 + Math.floor(e.detail.length / 100) / 3, 0)

    title: heading
    color: "#1F3BB8"
    onClosing: snooze()

    // Plain: a title is never markup.
    component Line: Text {
        color: "#FFFFFF"
        textFormat: Text.PlainText
        elide: Text.ElideRight
        Layout.fillWidth: true
    }

    ColumnLayout {
        anchors.fill: parent
        anchors.topMargin: 72 * u
        anchors.bottomMargin: 72 * u
        anchors.leftMargin: 88 * u
        anchors.rightMargin: 88 * u
        spacing: 0

        Line {
            text: root.heading
            color: "#DCE3FF"
            font.pixelSize: 24 * u
            font.weight: Font.DemiBold
        }
        Repeater {
            model: root.entries
            ColumnLayout {
                required property var modelData
                Layout.topMargin: root.single ? 20 * u : 14 * v
                spacing: root.single ? 20 * u : 0
                Line {
                    text: modelData.title
                    font.pixelSize: root.single ? 76 * u : 32 * v
                    font.weight: Font.Bold
                    font.letterSpacing: root.single ? -1.9 * u : 0
                    wrapMode: root.single ? Text.Wrap : Text.NoWrap
                    maximumLineCount: root.single ? 3 : 1
                }
                Line {
                    text: modelData.detail
                    color: "#DCE3FF"
                    font.pixelSize: root.single ? 24 * u : 20 * v
                    wrapMode: Text.Wrap
                    maximumLineCount: 10
                }
            }
        }
        Item { Layout.fillHeight: true }
        Row {
            spacing: 16 * u
            Button {
                id: startButton
                objectName: "start"
                text: root.startLabel
                font.pixelSize: 24 * u
                font.weight: Font.Bold
                horizontalPadding: 44 * u
                verticalPadding: 20 * u
                palette.buttonText: "#1F3BB8"
                background: Rectangle { radius: 12 * u; color: startButton.down ? "#DCE3FF" : "#FFFFFF" }
                onClicked: root.start()
            }
            Button {
                id: snoozeButton
                objectName: "snooze"
                text: root.snoozeLabel
                height: startButton.height
                font.pixelSize: 22 * u
                font.weight: Font.DemiBold
                horizontalPadding: 32 * u
                palette.buttonText: "#FFFFFF"
                background: Rectangle {
                    radius: 12 * u
                    color: snoozeButton.down ? "#6F84DE" : "transparent"
                    border.color: "#AEBBF5"
                    border.width: 2 * u
                }
                onClicked: root.snooze()
            }
        }
        Item { Layout.fillHeight: true; visible: root.rest.length > 0 }
        Rectangle {
            visible: root.rest.length > 0
            color: "#6F84DE"
            Layout.fillWidth: true
            Layout.preferredHeight: 1
            Layout.bottomMargin: 28 * u
        }
        RowLayout {
            visible: root.rest.length > 0
            spacing: 72 * u / Math.max(1, root.rest.length / 3)
            Repeater {
                model: root.rest
                ColumnLayout {
                    required property var modelData
                    spacing: 4 * u
                    Layout.maximumWidth: implicitWidth
                    Line { text: modelData.label; color: "#DCE3FF"; font.pixelSize: 20 * u }
                    Line { text: modelData.title; font.pixelSize: 20 * u; font.weight: Font.DemiBold }
                }
            }
            Item { Layout.fillWidth: true }
        }
    }
}
"""

SAMPLE = {
    "settings": {"late_after_minutes": 60, "snooze_minutes": 5, "working_minutes": 30},
    "exercises": [
        {"id": "sample-done", "title": "Comparing fractions", "subject": "Math", "checkin": "10:00", "minutes": 15,
         "status": "on_time", "due_at": "2026-01-01T10:00:00+01:00", "submitted_at": "2026-01-01T10:25:00+01:00"},
        {"id": "sample-due", "title": "Passé composé, 10 verbs", "subject": "French", "checkin": "13:00", "minutes": 15,
         "status": "due_now", "due_at": "2026-01-01T13:00:00+01:00", "submitted_at": None},
        {"id": "sample-next", "title": "Chapter 4 summary", "subject": "English", "checkin": "16:00", "minutes": 20,
         "status": "upcoming", "due_at": "2026-01-01T16:00:00+01:00", "submitted_at": None},
    ],
    "comments": [],
}


def load_config():
    """Return the server URL and the screen name, None without one."""
    path = Path.home() / ".config/easyfunlearning/reminder.toml"
    try:
        config = tomllib.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError) as err:
        sys.exit(f"Can't read {path}: {err}")
    url = config.get("url")
    if not url or not isinstance(url, str):
        sys.exit(f'{path} has no url. Add: url = "https://…"')
    return url.rstrip("/"), config.get("screen")


class App:
    def __init__(self, qt, url, screen_name, test=False):
        self.qt = qt
        self.url = url
        self.screen_name = screen_name
        self.test = test
        self.reminder = Reminder(time.time)
        self.network = QNetworkAccessManager()

        self.engine = QQmlApplicationEngine()
        self.engine.loadData(QML.encode())
        if not self.engine.rootObjects():
            sys.exit("The window failed to load, see above.")
        self.window = self.engine.rootObjects()[0]
        self.window.start.connect(self.start)
        self.window.snooze.connect(self.snooze)

        self.poll_timer = QTimer(interval=POLL_MS)
        self.poll_timer.timeout.connect(self.poll)
        # A focused window opens the URL asynchronously and must outlive that request.
        self.hide_timer = QTimer(interval=500, singleShot=True)
        self.hide_timer.timeout.connect(self.sync_window)
        # Later: Qt moves the windows of a removed screen after this signal.
        qt.screenAdded.connect(lambda _: QTimer.singleShot(0, self.on_screens_changed))
        qt.screenRemoved.connect(lambda _: QTimer.singleShot(0, self.on_screens_changed))

    def run(self):
        if self.test:
            self.on_today(SAMPLE)
        else:
            self.poll()
            self.poll_timer.start()

    def poll(self):
        reply = self.network.get(self.request("/api/today"))
        reply.finished.connect(lambda: self.on_reply(reply))

    def on_reply(self, reply):
        today = None
        status = http_status(reply)
        if status == 200:
            try:
                today = json.loads(reply.readAll().data())
            except ValueError as err:
                print(f"/api/today: no JSON: {err}")
        else:
            print(f"/api/today: {status or reply.errorString()}")
        reply.deleteLater()
        self.on_today(today)

    def on_today(self, today):
        events = self.reminder.on_today(today)
        self.sync_window()
        self.post(events)

    def start(self):
        path, events = self.reminder.start()
        if path is None:
            return
        self.post(events)
        url = self.url + ("/" if self.test else path)
        print(f"Start: opening {url}, accepted: {QDesktopServices.openUrl(QUrl(url))}")
        self.hide_timer.start()

    def snooze(self):
        self.post(self.reminder.snooze())
        self.sync_window()

    def post(self, events):
        if self.test:
            return
        for kind, ids in events:
            request = self.request("/api/events")
            request.setHeader(QNetworkRequest.KnownHeaders.ContentTypeHeader, "application/json")
            reply = self.network.post(request, json.dumps({"kind": kind, "exercise_ids": ids}).encode())
            reply.finished.connect(lambda reply=reply, kind=kind, ids=ids: self.on_posted(reply, kind, ids))

    def on_posted(self, reply, kind, ids):
        print(f"{kind} {', '.join(ids)}: {http_status(reply) or reply.errorString()}")
        reply.deleteLater()

    def request(self, path):
        request = QNetworkRequest(QUrl(self.url + path))
        request.setTransferTimeout(TIMEOUT_MS)
        return request

    def sync_window(self):
        popup = self.reminder.popup
        if popup is None:
            if not self.hide_timer.isActive():
                self.window.hide()
                if self.test:
                    self.qt.quit()
            return
        self.window.setProperty("heading", popup.heading)
        self.window.setProperty("entries", [{"title": title, "detail": detail} for title, detail in popup.entries])
        self.window.setProperty("rest", [{"label": label, "title": title} for label, title in popup.rest])
        self.window.setProperty("startLabel", popup.start_label)
        self.window.setProperty("snoozeLabel", popup.snooze_label)
        if not self.window.isVisible():
            self.place()

    def on_screens_changed(self):
        if self.reminder.popup:
            self.place()

    def place(self):
        screens = self.qt.screens()
        screen = next((s for s in screens if s.name() == self.screen_name), None)
        fullscreen = screen is not None and len(screens) > 1
        if fullscreen:
            geometry, show = screen.geometry(), self.window.showFullScreen
        else:
            screen = self.qt.primaryScreen()
            geometry, show = QRect(0, 0, 960, 600), self.window.showNormal
            geometry.moveCenter(screen.availableGeometry().center())
        # Under Wayland only a new surface can change screens.
        self.window.hide()
        self.window.setWindowState(Qt.WindowState.WindowNoState)
        # Qt derives the screen from the geometry on create, so setScreen() alone isn't enough.
        self.window.setScreen(screen)
        self.window.setGeometry(geometry)
        show()
        print(f"Popup on {screen.name()}, {'fullscreen' if fullscreen else 'window'}")


def http_status(reply):
    return reply.attribute(QNetworkRequest.Attribute.HttpStatusCodeAttribute)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--test", action="store_true", help="show a sample popup now, send nothing to the server")
    parser.add_argument("--list-screens", action="store_true", help="print the names for the config's screen key")
    args = parser.parse_args()
    if not args.list_screens:
        url, screen_name = load_config()

    sys.stdout.reconfigure(line_buffering=True)  # else the journal gets the log late, or never after SIGTERM
    signal.signal(signal.SIGINT, signal.SIG_DFL)  # Qt's event loop blocks Python's Ctrl+C handler
    qt = QGuiApplication(sys.argv[:1])
    qt.setDesktopFileName(APP_ID)
    qt.setQuitOnLastWindowClosed(False)

    if args.list_screens:
        for screen in qt.screens():
            size = screen.geometry()
            print(f"{screen.name()}: {size.width()}x{size.height()} at {size.x()},{size.y()}")
        return 0
    app = App(qt, url, screen_name, args.test)
    app.run()
    return qt.exec()


if __name__ == "__main__":
    sys.exit(main())
