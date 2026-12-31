import contextlib
import io
import json
import os
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from unittest import mock

import PySide6.QtQuick  # gives the window and its items their Quick types
from PySide6.QtCore import QObject, QPointF, Qt
from PySide6.QtGui import QDesktopServices, QGuiApplication, QWindow
from PySide6.QtTest import QTest

import reminder
from test_logic import answer, comment, exercise

TITLE = "Passé composé avec être et avoir, dix phrases "  # near the longest in use
SCRIPT = Path(reminder.__file__)
FULLSCREEN = QWindow.Visibility.FullScreen
WINDOWED = QWindow.Visibility.Windowed


def setUpModule():
    global qt, platform
    folder = tempfile.TemporaryDirectory()
    unittest.addModuleCleanup(folder.cleanup)
    config = Path(folder.name) / "screens.json"
    screen = {"y": 0, "width": 1920, "height": 1080, "logicalDpi": 96, "logicalBaseDpi": 96, "dpr": 1}
    config.write_text(json.dumps({"screens": [screen | {"name": "A", "x": 0}, screen | {"name": "B", "x": 1920}]}))
    platform = f"offscreen:configfile={config}"
    with mock.patch.dict(os.environ, QT_QPA_PLATFORM=platform):
        qt = QGuiApplication([])
    qt.setQuitOnLastWindowClosed(False)


class Server(ThreadingHTTPServer):
    def __init__(self):
        super().__init__(("127.0.0.1", 0), Handler)
        self.url = f"http://127.0.0.1:{self.server_port}"
        self.today = answer()
        self.body = None  # replaces today
        self.get_status = 200
        self.post_status = 204
        self.hang = None  # an Event: polls get no answer, and end when it is set
        self.polls = 0
        self.events = []
        threading.Thread(target=self.serve_forever, daemon=True).start()

    def stop(self):
        self.shutdown()
        self.server_close()


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        self.server.polls += 1
        if self.server.hang:
            self.server.hang.wait()
            return
        self.send_response(self.server.get_status if self.path == "/api/today" else 404)
        self.end_headers()
        self.wfile.write(self.server.body or json.dumps(self.server.today).encode())

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        self.server.events.append((self.path, body["kind"], body["exercise_ids"]))
        self.send_response(self.server.post_status)
        self.end_headers()

    def log_message(self, *args):
        pass


class ReminderTest(unittest.TestCase):
    def setUp(self):
        self.server = Server()
        self.addCleanup(self.server.stop)
        patcher = mock.patch.object(QDesktopServices, "openUrl", return_value=True)
        self.open_url = patcher.start()
        self.addCleanup(patcher.stop)

    def app(self, screen="B", url=None, **options):
        app = reminder.App(qt, url or self.server.url, screen, **options)
        self.addCleanup(self.stop, app)
        app.run()
        return app

    def stop(self, app):
        app.poll_timer.stop()
        app.hide_timer.stop()
        app.reminder.popup = None
        app.window.hide()

    def wait(self, condition):
        deadline = time.monotonic() + 5
        while not condition():
            self.assertLess(time.monotonic(), deadline, "timed out")
            QTest.qWait(10)

    def open(self, screen="B"):
        self.server.today = answer(exercise("a", "due_now"), exercise("b", "upcoming", "16:00"))
        app = self.app(screen)
        self.wait(app.window.isVisible)
        self.wait(lambda: self.server.events)
        self.assertEqual(self.server.events, [("/api/events", "reminded", ["a"])])
        self.server.events.clear()
        return app

    def click(self, app, name):
        button = app.window.findChild(QObject, name)
        centre = button.mapToScene(QPointF(button.width() / 2, button.height() / 2)).toPoint()
        QTest.mouseClick(app.window, Qt.MouseButton.LeftButton, Qt.KeyboardModifier.NoModifier, centre)

    def assertPlaced(self, app, screen, visibility):
        self.assertEqual((app.window.screen().name(), app.window.visibility()), (screen, visibility))

    def test_fullscreen_on_the_configured_screen(self):
        app = self.open()
        self.assertPlaced(app, "B", FULLSCREEN)
        self.assertEqual(app.window.property("heading"), "Your 13:00 check-in")
        texts = [item.property("text") for item in items(app.window.contentItem())]
        for text in "T: a", "French, 15 min. Late after 14:00.", "5 more minutes", "Due at 16:00", "T: b":
            self.assertIn(text, texts)

    def test_many_entries_fit(self):
        nice = [comment(TITLE + i, "nice") for i in "klmnopqrs"]
        again = [comment(i, "again") for i in "tuvwxyABC"]
        for ids, comments in ("abcde", []), ("abcdefgh", []), ("abcdefgh", again + nice), ("", nice), \
                ("a", nice), ("abcd", nice):
            with self.subTest(due=len(ids), comments=len(comments)):
                self.server.today = answer(*(exercise(i, "late") for i in ids), exercise("z", "upcoming", "16:00"),
                                           comments=comments)
                app = self.app()
                self.wait(app.window.isVisible)
                QTest.qWait(50)
                layout = app.window.contentItem().childItems()[0]
                self.assertLessEqual(layout.implicitHeight(), layout.height())
                self.assertFalse([i.property("text") for i in items(layout) if i.property("truncated")])

    def test_comments_only(self):
        self.server.today = answer(exercise("z", "upcoming", "16:00"),
                                   comments=[comment(i, "nice") for i in "ab"])
        app = self.app()
        self.wait(app.window.isVisible)
        QTest.qWait(50)
        texts = [item.property("text") for item in items(app.window.contentItem())]
        for text in "About your work", "Nice work", "Open", "Close":
            self.assertIn(text, texts)
        self.click(app, "start")
        self.assertEqual(self.open_url.call_args.args[0].toString(), f"{self.server.url}/")
        self.wait(lambda: not app.window.isVisible())
        self.assertEqual(self.server.events, [])

    def test_unknown_screen(self):
        app = self.open("X")
        self.assertPlaced(app, "A", WINDOWED)
        self.assertEqual((app.window.width(), app.window.height()), (960, 600))

    def test_single_screen(self):
        with mock.patch.object(qt, "screens", return_value=qt.screens()[:1]):
            self.assertPlaced(self.open("A"), "A", WINDOWED)

    def test_screen_unplugged_and_back(self):
        app = self.open()
        a, b = qt.screens()
        with mock.patch.object(qt, "screens", return_value=[a]):
            qt.screenRemoved.emit(b)
            self.wait(lambda: app.window.visibility() == WINDOWED)
            self.assertPlaced(app, "A", WINDOWED)
        qt.screenAdded.emit(b)
        self.wait(lambda: app.window.visibility() == FULLSCREEN)
        self.assertPlaced(app, "B", FULLSCREEN)
        self.assertEqual(self.server.events, [])

    def test_closing_and_snooze_button(self):
        ways = {"closing": lambda app: app.window.close(), "button": lambda app: self.click(app, "snooze")}
        for name, close in ways.items():
            with self.subTest(name):
                self.server.events.clear()
                app = self.open()
                close(app)
                self.assertFalse(app.window.isVisible())
                self.wait(lambda: self.server.events)
                self.assertEqual(self.server.events, [("/api/events", "snoozed", ["a"])])
                polls = self.server.polls
                app.poll()
                self.wait(lambda: self.server.polls > polls)

    def test_start(self):
        app = self.open()
        self.click(app, "start")
        self.click(app, "start")
        self.open_url.assert_called_once()
        self.assertEqual(self.open_url.call_args.args[0].toString(), f"{self.server.url}/e/a")
        app.sync_window()  # an answer that arrives now must not hide the window early
        self.assertTrue(app.window.isVisible())
        self.wait(lambda: not app.window.isVisible())
        self.wait(lambda: self.server.events)
        self.assertEqual(self.server.events, [("/api/events", "started", ["a"])])

    def test_work_submitted_elsewhere(self):
        app = self.open()
        self.server.today = answer(exercise("a", "on_time", submitted="13:10"))
        app.poll()
        self.wait(lambda: not app.window.isVisible())
        QTest.qWait(50)
        self.assertEqual(self.server.events, [])

    def test_no_answer(self):
        closed = Server()
        closed.stop()
        self.server.hang = threading.Event()
        self.addCleanup(self.server.hang.set)
        for name, url in ("closed port", closed.url), ("hanging server", self.server.url):
            with self.subTest(name), \
                    mock.patch.object(reminder, "POLL_MS", 300), mock.patch.object(reminder, "TIMEOUT_MS", 100):
                app = self.app(url=url)
                with mock.patch.object(app, "on_today", side_effect=app.on_today) as on_today:
                    self.wait(lambda: on_today.call_count >= 2)
                self.assertEqual({call.args[0] for call in on_today.call_args_list}, {None})
                self.assertFalse(app.window.isVisible())
        self.assertGreaterEqual(self.server.polls, 2)

    def test_failed_answer_keeps_the_popup(self):
        app = self.open()
        self.server.today = answer()  # would hide the popup if the app used it
        for status, body in (500, None), (200, b"<html>Bad gateway</html>"):
            with self.subTest(status=status), \
                    mock.patch.object(app, "on_today", side_effect=app.on_today) as on_today, \
                    contextlib.redirect_stdout(io.StringIO()) as log:
                self.server.get_status, self.server.body = status, body
                app.poll()
                self.wait(lambda: on_today.called)
                on_today.assert_called_once_with(None)
                self.assertTrue(app.window.isVisible())
                self.assertIn("/api/today: ", log.getvalue())

    def test_failed_post_is_dropped(self):
        app = self.open()
        self.server.post_status = 500
        with contextlib.redirect_stdout(io.StringIO()) as log:
            app.window.close()
            self.wait(lambda: "snoozed a: 500\n" in log.getvalue())
            polls = self.server.polls
            app.poll()
            self.wait(lambda: self.server.polls > polls)
            QTest.qWait(50)
        self.assertEqual(log.getvalue().count("snoozed"), 1)
        self.assertEqual(self.server.events, [("/api/events", "snoozed", ["a"])])

    def test_sample_popup_sends_nothing(self):
        for name, opened in ("start", 1), ("snooze", 0), ("close", 0):
            with self.subTest(name), mock.patch.object(qt, "quit") as quit:
                self.open_url.reset_mock()
                app = self.app(test=True)
                self.assertPlaced(app, "B", FULLSCREEN)
                QTest.qWait(50)
                if name == "close":
                    app.window.close()
                else:
                    self.click(app, name)
                self.wait(lambda: quit.called)
                self.assertEqual([c.args[0].toString() for c in self.open_url.call_args_list],
                                 [f"{self.server.url}/"] * opened)
        self.assertEqual((self.server.polls, self.server.events), (0, []))


def items(item):
    yield item
    for child in item.childItems():
        yield from items(child)


# Runs main() and closes each popup as the kid would.
CLOSE_POPUPS = """
import reminder
from PySide6.QtCore import QTimer

place = reminder.App.place

def place_and_close(app):
    place(app)
    QTimer.singleShot(50, app.window.close)

reminder.POLL_MS = 50
reminder.App.place = place_and_close
raise SystemExit(reminder.main())
"""

# Runs main() up to the point where the app would start.
PRINT_APP_ID = """
import sys

import reminder
from PySide6.QtGui import QGuiApplication

reminder.App.run = lambda app: sys.exit(print(QGuiApplication.desktopFileName()))
reminder.main()
"""


class CommandTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.config = Path(folder.name) / ".config/easyfunlearning/reminder.toml"
        self.config.parent.mkdir(parents=True)
        self.env = os.environ | {"HOME": folder.name, "QT_QPA_PLATFORM": platform}

    def run_python(self, *args):
        return subprocess.run([sys.executable, *args], env=self.env, cwd=SCRIPT.parent, capture_output=True, text=True,
                              timeout=30)

    def run_script(self, *args):
        return self.run_python(SCRIPT, *args)

    def test_list_screens_needs_no_config(self):
        result = self.run_script("--list-screens")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, "A: 1920x1080 at 0,0\nB: 1920x1080 at 1920,0\n")

    def test_app_id_matches_the_kwin_rule(self):
        self.config.write_text('url = "http://127.0.0.1:9"\n')
        result = self.run_python("-c", PRINT_APP_ID)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, "com.f1code.easyfunlearning.reminder\n")

    def test_bad_config(self):
        for content in None, "", "url = ", "url = 5":
            with self.subTest(content=content):
                if content is not None:
                    self.config.write_text(content)
                result = self.run_script()
                self.assertEqual(result.returncode, 1)
                self.assertIn(str(self.config), result.stderr)

    def test_sample_popup(self):
        server = Server()
        self.addCleanup(server.stop)
        self.config.write_text(f'url = "{server.url}/"\nscreen = "B"\n')
        process = subprocess.Popen([sys.executable, SCRIPT, "--test"], env=self.env, stdout=subprocess.PIPE, text=True)
        with process:
            timeout = threading.Timer(20, process.kill)  # readline() has none
            timeout.start()
            self.addCleanup(timeout.cancel)
            self.assertEqual(process.stdout.readline(), "Popup on B, fullscreen\n")
            time.sleep(0.3)
            self.assertIsNone(process.poll())
            process.kill()
        self.assertEqual((server.polls, server.events), (0, []))

    def test_closing_keeps_polling(self):
        server = Server()
        self.addCleanup(server.stop)
        server.today = answer(exercise("a", "due_now"))
        self.config.write_text(f'url = "{server.url}"\n')
        process = subprocess.Popen([sys.executable, "-c", CLOSE_POPUPS], env=self.env, cwd=SCRIPT.parent,
                                   stdout=subprocess.DEVNULL)
        with process:
            self.addCleanup(process.kill)
            deadline = time.monotonic() + 20
            while len(server.events) < 2 and process.poll() is None and time.monotonic() < deadline:
                time.sleep(0.02)
            polls = server.polls
            time.sleep(0.5)
            self.assertIsNone(process.poll())
            self.assertGreater(server.polls, polls)
            process.kill()
        self.assertEqual([kind for _, kind, _ in server.events], ["reminded", "snoozed"])

    def test_closing_the_sample_ends_the_process(self):
        self.config.write_text('url = "http://127.0.0.1:9"\n')
        result = self.run_python("-c", CLOSE_POPUPS, "--test")
        self.assertEqual(result.returncode, 0, result.stderr)
