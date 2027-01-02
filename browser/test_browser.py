import json
import socket
import subprocess
import tempfile
import time
import unittest
from datetime import datetime, timedelta, timezone
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode
from urllib.request import Request, urlopen

from playwright.sync_api import expect, sync_playwright

ROOT = Path(__file__).resolve().parent.parent
TOKEN = "test-token"
PASSWORD = "test-password"
SLUGS = ["kid", "kid-blocked", "comment", "comment-blocked", "answered", "unanswered"]
FAILED = "The preview failed. Your text is safe: press Edit."

base = today = browser = None


def setUpModule():
    global base, today, browser
    tmp = tempfile.TemporaryDirectory()
    unittest.addModuleCleanup(tmp.cleanup)
    server = Path(tmp.name, "server")
    subprocess.run(["go", "build", "-o", server, "./cmd/easyfunlearning"], cwd=ROOT, check=True)
    admin_hash = subprocess.run([server, "hash-password"], input=PASSWORD, capture_output=True,
                                text=True, check=True).stdout.strip()

    # The server has no fake clock: pick the zone where it is 12:xx, before the
    # 13:00 check-in and far from midnight.
    utc_hour = datetime.now(timezone.utc).hour
    today = datetime.now(timezone(timedelta(hours=12 - utc_hour))).date().isoformat()
    with socket.socket() as s:
        s.bind(("", 0))
        port = s.getsockname()[1]
    # Not 127.0.0.1: Chrome takes the Secure session cookie over http from localhost.
    base = f"http://localhost:{port}"
    log = Path(tmp.name, "server.log")
    with log.open("w") as out:
        process = subprocess.Popen([server], stdout=out, stderr=out, env={
            "EFL_DB": str(Path(tmp.name, "test.db")),
            "EFL_API_TOKEN": TOKEN,
            "EFL_ADMIN_HASH": admin_hash,
            "EFL_SESSION_KEY": "k" * 32,
            "EFL_TIMEZONE": f"Etc/GMT{utc_hour - 12:+d}",
            "PORT": str(port),
        })
    unittest.addModuleCleanup(process.wait)
    unittest.addModuleCleanup(process.terminate)
    wait_for_server(process, log)

    files = [{"name": f"{today}-{slug}.md", "content": exercise(slug)} for slug in SLUGS]
    post("/api/publish", json.dumps({"date": today, "files": files}), {"Authorization": f"Bearer {TOKEN}"})

    playwright = sync_playwright().start()
    unittest.addModuleCleanup(playwright.stop)
    browser = playwright.chromium.launch(channel="chrome")
    unittest.addModuleCleanup(browser.close)


def wait_for_server(process, log):
    deadline = time.monotonic() + 10
    while True:
        try:
            urlopen(base, timeout=1).close()
            return
        except (URLError, TimeoutError):
            if process.poll() is not None or time.monotonic() > deadline:
                raise RuntimeError(f"the server did not start:\n{log.read_text()}")
            time.sleep(0.05)


def exercise(slug):
    return f"""---
id: {today}-{slug}
title: Title of {slug}
subject: Math
checkin: "13:00"
minutes: 5
---
Solve $x^2 = 4$.
"""


def post(path, body, headers):
    try:
        urlopen(Request(base + path, body.encode(), headers), timeout=5).close()
    except HTTPError as e:
        e.add_note(e.read().decode())  # a refused publish lists its problems only here
        raise


def post_answer(slug):
    post(f"/e/{today}-{slug}", urlencode({"answer": f"Answer to {slug}"}), {})


class BrowserTest(unittest.TestCase):
    def setUp(self):
        context = browser.new_context()
        self.addCleanup(context.close)
        context.set_default_timeout(5000)
        self.page = context.new_page()
        self.errors = []
        self.page.on("pageerror", self.errors.append)
        self.page.on("response", lambda r: r.status >= 400 and self.errors.append(f"{r.status} {r.url}"))

    def tearDown(self):
        self.assertEqual(self.errors, [], "uncaught JavaScript errors or HTTP errors")

    def visit(self, path):
        response = self.page.goto(base + path)
        self.assertEqual(response.status, 200)
        self.assertEqual(self.page.url, base + path)

    def log_in(self):
        self.visit("/admin/login")
        self.page.get_by_label("Password").fill(PASSWORD)
        self.click_through("Log in")
        self.assertEqual(self.page.url, base + "/admin")

    def click(self, name):
        self.page.get_by_role("button", name=name, exact=True).click()

    def click_through(self, name):
        """Click and wait for the next page's load, which deferred scripts precede."""
        with self.page.expect_navigation():
            self.click(name)

    def draft(self, slug):
        return self.page.evaluate("key => localStorage.getItem(key)", f"draft:{today}-{slug}")

    def check_preview(self, box, text):
        box.fill(text)
        self.click("Preview")
        preview = self.page.locator("#preview")
        expect(preview.locator("strong")).to_have_text("bold")
        expect(preview.locator(".katex")).to_be_visible()
        expect(box).to_be_hidden()

    def check_failed_preview(self, box, text):
        self.page.route("**/preview", lambda route: route.abort())
        box.fill(text)
        self.click("Preview")
        expect(self.page.locator("#preview")).to_have_text(FAILED)
        expect(box).to_be_hidden()

    def check_edit(self, box, text):
        self.click("Edit")
        expect(box).to_be_visible()
        expect(self.page.locator("#preview")).to_be_hidden()
        self.assertEqual(box.input_value(), text)

    def test_kid_preview_draft_and_submit(self):
        text = "Kid **bold**\n\n- $x^2$\n- two\n"
        box = self.page.locator("#answer")
        self.visit(f"/e/{today}-kid")
        self.check_preview(box, text)
        self.check_edit(box, text)
        self.page.reload()
        self.assertEqual(box.input_value(), text)
        self.assertEqual(self.draft("kid"), text)
        self.click_through("Submit")
        self.assertIsNone(self.draft("kid"))
        self.assertEqual(box.input_value(), text)

    def test_kid_preview_failure(self):
        text = "Kid blocked\n\nsecond line"
        box = self.page.locator("#answer")
        self.visit(f"/e/{today}-kid-blocked")
        self.check_failed_preview(box, text)
        self.check_edit(box, text)
        self.click_through("Submit")
        self.assertIsNone(self.draft("kid-blocked"))
        self.assertEqual(box.input_value(), text)

    def test_comment_sent_while_previewing(self):
        text = "Comment **bold**\n\n$y^3$\n"
        box = self.page.locator("#comment")
        post_answer("comment")
        self.log_in()
        self.visit(f"/admin/e/{today}-comment")
        self.check_preview(box, text)
        self.click_through("Nice work")
        self.visit(f"/admin/e/{today}-comment")
        self.assertEqual(box.input_value(), text)

    def test_comment_preview_failure(self):
        text = "Comment blocked\n\nsecond line"
        box = self.page.locator("#comment")
        post_answer("comment-blocked")
        self.log_in()
        self.visit(f"/admin/e/{today}-comment-blocked")
        self.check_failed_preview(box, text)
        self.check_edit(box, text)

    def test_every_page_loads_without_errors(self):
        post_answer("answered")
        self.log_in()
        for path in [
            "/",
            f"/e/{today}-answered",
            f"/e/{today}-unanswered",
            f"/admin?date={today}",
            f"/admin/e/{today}-answered",
            f"/admin/e/{today}-unanswered",
        ]:
            with self.subTest(path=path):
                self.visit(path)
                expect(self.page.locator("body")).to_contain_text("Title of")
