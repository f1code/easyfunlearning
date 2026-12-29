"""When the popup opens, what it says and which events the server gets (docs/SPEC.md section 8)."""

import logging
from datetime import datetime, timedelta
from typing import NamedTuple

log = logging.getLogger(__name__)


class Popup(NamedTuple):
    heading: str
    due: list[tuple[str, str]]  # title, detail
    rest: list[tuple[str, str]]  # label, title
    snooze_label: str


class Reminder:
    # ponytail: now() is the wall clock, so a clock change shifts snooze and quiet time;
    # time.clock_gettime(time.CLOCK_BOOTTIME) avoids that and still counts sleep.
    def __init__(self, now):
        self.popup = None
        self._now = now
        self._quiet_until = 0
        self._due_ids = []
        self._reminded = set()

    def on_today(self, today):
        """Take the parsed /api/today answer, None if the request failed. Return the events to post."""
        if today is None:
            return []
        try:
            due = [e for e in today["exercises"] if e["status"] in ("due_now", "late")]
            due_ids = [e["id"] for e in due]
            popup = _popup(today, due)
            settings = today["settings"]
            self._snooze_time, self._working_time = (
                timedelta(minutes=settings["snooze_minutes"]), timedelta(minutes=settings["working_minutes"]))
        except (KeyError, TypeError, ValueError, OverflowError):
            log.exception("unusable answer from /api/today")
            return []

        if not due:
            self.popup = None
            return []
        if self._now() < self._quiet_until:
            return []
        self.popup = popup
        self._due_ids = due_ids
        new = [i for i in due_ids if i not in self._reminded]
        self._reminded.update(new)
        return [("reminded", new)] if new else []

    def start(self):
        """Return the path to open, None if no popup was open, and the events to post."""
        if self.popup is None:
            return None, []
        ids = self._due_ids
        self._close(self._working_time)
        return f"/e/{ids[0]}" if len(ids) == 1 else "/", [("started", ids)]

    def snooze(self):
        """Return the events to post. Call it too when the kid closes the popup another way."""
        if self.popup is None:
            return []
        self._close(self._snooze_time)
        return [("snoozed", self._due_ids)]

    def _close(self, quiet_time):
        self.popup = None
        self._quiet_until = self._now() + quiet_time.total_seconds()


def _popup(today, due):
    settings = today["settings"]
    checkins = {e["checkin"] for e in due}
    snooze = settings["snooze_minutes"]
    return Popup(
        heading=f"Your {checkins.pop()} check-in" if len(checkins) == 1 else "Your check-ins",
        due=[(e["title"], _detail(e, settings["late_after_minutes"])) for e in due],
        rest=[(_label(e), e["title"]) for e in today["exercises"] if e not in due],
        snooze_label="1 more minute" if snooze == 1 else f"{snooze} more minutes",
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
    return f"Due at {datetime.fromisoformat(exercise['due_at']):%H:%M}"
