"""When the popup opens, what it says and which events the server gets (docs/SPEC.md section 8)."""

import logging
from datetime import datetime, timedelta
from typing import NamedTuple

log = logging.getLogger(__name__)


class Popup(NamedTuple):
    heading: str
    entries: list[tuple[str, str]]  # title, detail
    rest: list[tuple[str, str]]  # label, title
    start_label: str
    snooze_label: str


class Reminder:
    # ponytail: now() is the wall clock, so a clock change shifts snooze and quiet time;
    # time.clock_gettime(time.CLOCK_BOOTTIME) avoids that and still counts sleep.
    def __init__(self, now):
        self.popup = None
        self._now = now
        self._quiet_until = 0
        self._due_ids = []
        self._again_ids = []
        self._nice = []  # keys of the comments in the open popup
        self._nice_shown = set()
        self._reminded = set()

    def on_today(self, today):
        """Take the parsed /api/today answer, None if the request failed. Return the events to post."""
        if today is None:
            return []
        try:
            due = [e for e in today["exercises"] if e["status"] in ("due_now", "late")]
            due_ids = [e["id"] for e in due]
            again = [c for c in today["comments"] if c["kind"] == "again"]
            again_ids = [c["exercise_id"] for c in again]
            nice = [c for c in today["comments"] if c["kind"] == "nice" and _key(c) not in self._nice_shown]
            nice_keys = [_key(c) for c in nice]
            popup = _popup(today, due, again, nice)
            settings = today["settings"]
            self._snooze_time, self._working_time = (
                timedelta(minutes=settings["snooze_minutes"]), timedelta(minutes=settings["working_minutes"]))
        except (KeyError, TypeError, ValueError, OverflowError):
            log.exception("unusable answer from /api/today")
            return []

        if not popup.entries:
            self.popup = None
            return []
        if self._now() < self._quiet_until:
            return []
        self.popup = popup
        self._due_ids, self._again_ids, self._nice = due_ids, again_ids, nice_keys
        new = [i for i in due_ids if i not in self._reminded]
        self._reminded.update(new)
        return [("reminded", new)] if new else []

    def start(self):
        """Return the path to open, None if no popup was open, and the events to post."""
        if self.popup is None:
            return None, []
        ids = self._due_ids + self._again_ids + [i for i, _ in self._nice]
        # A comment for information starts no work.
        self._close(self._working_time if self._due_ids or self._again_ids else self._snooze_time)
        return f"/e/{ids[0]}" if len(ids) == 1 else "/", self._events("started")

    def snooze(self):
        """Return the events to post. Call it too when the kid closes the popup another way."""
        if self.popup is None:
            return []
        self._close(self._snooze_time)
        return self._events("snoozed")

    def _events(self, kind):
        return [(kind, self._due_ids)] if self._due_ids else []

    def _close(self, quiet_time):
        self.popup = None
        self._nice_shown.update(self._nice)
        self._quiet_until = self._now() + quiet_time.total_seconds()


def _key(comment):
    return comment["exercise_id"], comment["sent_at"]


def _popup(today, due, again, nice):
    settings = today["settings"]
    checkins = {e["checkin"] for e in due}
    snooze = settings["snooze_minutes"]
    heading = "About your work"
    if due:
        heading = f"Your {checkins.pop()} check-in" if len(checkins) == 1 else "Your check-ins"
    entries = [(e["title"], _detail(e, settings["late_after_minutes"])) for e in due]
    entries += [(c["title"], f"{c['subject']}. {c['label']}.") for c in again]
    if nice:
        entries.append((nice[0]["label"], ", ".join(c["title"] for c in nice)))
    snooze_label = "1 more minute" if snooze == 1 else f"{snooze} more minutes"
    listed = {e["id"] for e in due} | {c["exercise_id"] for c in again + nice}
    return Popup(
        heading=heading,
        entries=entries,
        rest=[(_label(e), e["title"]) for e in today["exercises"] if e["id"] not in listed],
        start_label="Start" if due else "Open",
        snooze_label=snooze_label if due or again else "Close",
    )


def _detail(exercise, late_after_minutes):
    late = "Late."
    if exercise["status"] == "due_now":
        late_at = datetime.fromisoformat(exercise["due_at"]) + timedelta(minutes=late_after_minutes)
        late = f"Late after {late_at:%H:%M}."
    return f"{exercise['subject']}, {exercise['minutes']} min. {late}"


def _label(exercise):
    if exercise["status"] in ("on_time", "submitted_late"):
        return f"Done at {datetime.fromisoformat(exercise['submitted_at']):%H:%M}"
    if exercise["status"] == "missing":  # as on the Today page
        return "Late"
    return f"Due at {datetime.fromisoformat(exercise['due_at']):%H:%M}"
