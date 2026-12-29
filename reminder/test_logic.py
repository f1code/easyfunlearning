import unittest

from logic import Reminder


def exercise(id, status, checkin="13:00", submitted=None):
    return {
        "id": id, "title": f"T: {id}", "subject": "French", "checkin": checkin, "minutes": 15,
        "status": status, "due_at": f"2026-12-29T{checkin}:00+01:00",
        "submitted_at": submitted and f"2026-12-29T{submitted}:00+01:00", "question": f"Question {id}\n",
    }


def answer(*exercises, **settings):
    return {
        "settings": {"timezone": "Europe/Brussels", "checkins": ["10:00", "13:00", "16:00"],
                     "late_after_minutes": 60, "missing_after": "19:00",
                     "snooze_minutes": 5, "working_minutes": 30} | settings,
        "server_time": "2026-12-29T13:05:00+01:00",
        "date": "2026-12-29",
        "exercises": list(exercises),
    }


class ReminderTest(unittest.TestCase):
    def setUp(self):
        self.now = 1_800_000_000
        self.reminder = Reminder(lambda: self.now)

    def poll(self, *exercises, after=0, **settings):
        self.now += after * 60
        return self.reminder.on_today(answer(*exercises, **settings))

    def assertOpen(self):
        self.assertIsNotNone(self.reminder.popup)

    def assertClosed(self):
        self.assertIsNone(self.reminder.popup)

    def test_snooze(self):
        a = exercise("a", "due_now")
        self.assertEqual(self.poll(a), [("reminded", ["a"])])
        self.assertOpen()
        self.assertEqual(self.poll(a, after=1), [])
        self.assertOpen()

        self.assertEqual(self.reminder.snooze(), [("snoozed", ["a"])])
        self.assertClosed()
        for _ in range(4):
            self.assertEqual(self.poll(a, after=1), [])
            self.assertClosed()
        self.assertEqual(self.poll(a, after=1), [])
        self.assertOpen()

    def test_start_stays_quiet_through_the_next_checkin(self):
        self.poll(exercise("a", "due_now", "10:00"))
        self.assertEqual(self.reminder.start(), ("/e/a", [("started", ["a"])]))
        self.assertClosed()

        both = exercise("a", "late", "10:00"), exercise("b", "due_now")
        self.assertEqual(self.poll(*both, after=29), [])
        self.assertClosed()
        self.assertEqual(self.poll(*both, after=1), [("reminded", ["b"])])
        self.assertEqual([title for title, _ in self.reminder.popup.due], ["T: a", "T: b"])

    def test_several_due(self):
        both = exercise("a", "due_now"), exercise("b", "due_now")
        self.assertEqual(self.poll(*both), [("reminded", ["a", "b"])])
        self.assertEqual(self.reminder.popup.heading, "Your 13:00 check-in")
        self.assertEqual(self.reminder.snooze(), [("snoozed", ["a", "b"])])
        self.poll(*both, after=5)
        self.assertEqual(self.reminder.start(), ("/", [("started", ["a", "b"])]))

    def test_early_submission(self):
        self.assertEqual(self.poll(exercise("a", "on_time", submitted="09:30")), [])
        self.assertClosed()

    def test_late_login(self):
        self.assertEqual(self.poll(exercise("a", "due_now", "10:00")), [("reminded", ["a"])])
        self.assertEqual(self.reminder.popup.due, [("T: a", "French, 15 min. Late after 11:00.")])

    def test_two_unfinished_checkins(self):
        self.poll(exercise("a", "late", "10:00"), exercise("b", "due_now"))
        self.assertEqual(self.reminder.popup.heading, "Your check-ins")
        self.assertEqual(self.reminder.popup.due, [
            ("T: a", "French, 15 min. Late."),
            ("T: b", "French, 15 min. Late after 14:00."),
        ])

    def test_server_unreachable(self):
        a = exercise("a", "due_now")
        self.assertEqual(self.reminder.on_today(None), [])
        self.assertClosed()

        self.poll(a)
        before = self.reminder.popup
        self.assertEqual(self.reminder.on_today(None), [])
        self.assertEqual(self.reminder.popup, before)

        self.reminder.snooze()
        self.now += 5 * 60
        self.assertEqual(self.reminder.on_today(None), [])
        self.assertClosed()
        self.poll(a)
        self.assertOpen()

    def test_submitted_while_open(self):
        self.poll(exercise("a", "due_now"))
        self.assertEqual(self.poll(exercise("a", "on_time", submitted="13:20"), after=1), [])
        self.assertClosed()

    def test_after_missing_after(self):
        self.poll(exercise("a", "late"), exercise("b", "late", "16:00"))
        self.assertEqual(self.poll(exercise("a", "missing"), exercise("b", "missing", "16:00"), after=1), [])
        self.assertClosed()

    def test_rest(self):
        self.poll(exercise("a", "on_time", "10:00", "10:25"), exercise("b", "submitted_late", "10:00", "11:40"),
                  exercise("c", "due_now"), exercise("d", "not_due", "16:00"))
        self.assertEqual(self.reminder.popup.rest, [
            ("Done at 10:25", "T: a"), ("Done at 11:40", "T: b"), ("Due at 16:00", "T: d"),
        ])

    def test_minutes_come_from_the_last_answer(self):
        a = exercise("a", "due_now")
        self.poll(a)
        self.assertEqual(self.reminder.popup.snooze_label, "5 more minutes")
        self.poll(a, snooze_minutes=1)
        self.assertEqual(self.reminder.popup.snooze_label, "1 more minute")
        self.reminder.snooze()
        self.poll(a, after=1, working_minutes=2)
        self.assertOpen()
        self.reminder.start()
        self.poll(a, after=1)
        self.assertClosed()
        self.poll(a, after=1)
        self.assertOpen()

    def test_unusable_answer(self):
        no_exercises = answer()
        del no_exercises["exercises"]
        no_minutes = answer(exercise("b", "due_now"))
        del no_minutes["settings"]["working_minutes"]
        no_title = answer(exercise("b", "due_now"))
        del no_title["exercises"][0]["title"]
        bad_time = answer(exercise("b", "due_now", "25:00"))
        text_snooze = answer(exercise("b", "due_now"), snooze_minutes="5")
        huge_snooze = answer(exercise("b", "due_now"), snooze_minutes=10**13)
        huge_late = answer(exercise("b", "due_now"), late_after_minutes=10**13)
        text_working = answer(exercise("b", "due_now"), working_minutes="30")

        def check():
            before = self.reminder.popup
            for bad in (no_exercises, no_minutes, no_title, bad_time, text_snooze, huge_snooze,
                        huge_late, text_working, [], {"exercises": None}):
                with self.subTest(bad=bad), self.assertLogs("logic", "ERROR"):
                    self.assertEqual(self.reminder.on_today(bad), [])
                self.assertEqual(self.reminder.popup, before)

        check()
        self.assertClosed()
        self.poll(exercise("a", "due_now"))
        check()
        self.assertEqual(self.reminder.snooze(), [("snoozed", ["a"])])

    def test_click_without_popup(self):
        a = exercise("a", "due_now")
        self.poll(a)
        self.poll(exercise("a", "on_time", submitted="13:20"))
        self.assertEqual(self.reminder.start(), (None, []))
        self.assertEqual(self.reminder.snooze(), [])
        self.poll(exercise("b", "due_now"))
        self.assertOpen()
