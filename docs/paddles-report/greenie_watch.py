# -*- coding: utf-8 -*-
"""Pushes the greenie board and the pass card the moment a pass is graded.

Operator 2026-11-06: "push the cards and board once a pass has been done (instant)".
Runs all the time on the dev box (scheduled task "Readback Greenie Watch", started at
logon, restarted if it stops): every 15 seconds it counts the "Paddles: pass" lines in
each rig's log for today; when one rig has a new one it waits a few seconds, so the
pass's track, pattern and context lines are written too, then runs
greenie_post.py --refresh, which redraws the board, edits the Discord message and
posts a card for each new pass. The hourly task stays as the backstop.

Field landings ride on it too: every poll it counts the "Approach graded" lines in the Senaki, Kobuleti and Batumi Tower day logs of the Day
and Night rigs; on a new one it waits a few seconds (the "Approach track" line follows) and runs
field_card.py --post, a card for each Venom / Raider landing to the field cards channel.

Two more jobs ride on the same loop: twenty minutes after the last pass of a recovery it posts the
recovery summary (recovery_summary.py --post), and once an hour it refreshes the rolling 30-day report
(weekly_report.py --monthly --post), one message edited in place (operator 2026-11-22: hourly; the
7-day weekly report was dropped 2026-12-06); on Sunday after 20:00 it still
posts the Marshal report (marshal_report.py --post). The pattern report was dropped 2026-12-17.

Run:  pythonw -I docs/paddles-report/greenie_watch.py
"""
import datetime as dt
import os
import subprocess
import sys
import time
import urllib.error
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
RIGS = [("Day", "192.168.1.220"), ("Night", "192.168.1.221"), ("Foothold", "192.168.1.222")]
POLL_S = 15
CARD_S = 60  # refresh again this long after a new pass: the held wave-off / bolter card (pass_cards.HOLD_S)
MARSHAL_S = 10 * 60 + 30  # post a Marshal card this long after a pass (marshal_card.py SETTLE is 10 min after hand-off)
QUIET_S = 20 * 60 + 30  # a recovery is over when no pass has come for this long
WEEK_FILE = os.path.join(os.path.expanduser("~"), "readback-greenie-weekly.json")
SETTLE_S = 8  # the pass line is the last of the pass's log lines; give the rest a moment to be written
MARK = b'"message":"Paddles: pass"'
FIELD_RIGS = [("Day", "192.168.1.220"), ("Night", "192.168.1.221")]  # the rigs with a Senaki Tower
FIELD_MARK = b'"message":"Approach graded"'


def count(host, day):
    """The number of graded passes in this rig's Paddles log for the day, or None if the rig didn't answer."""
    try:
        with urllib.request.urlopen("http://%s:7000/api/lso-log?date=%s" % (host, day), timeout=20) as r:
            body = r.read()
            if "html" in r.headers.get("Content-Type", ""):
                return None
    except (urllib.error.URLError, OSError):
        return None
    return body.count(MARK)


FIELD_TOWERS = ("Senaki", "Kobuleti", "Batumi")  # towers run with --approach-grade (Kobuleti + Batumi since 2026-11-27)


def field_count(host, day):
    """The number of graded field landings in this rig's grading towers' logs for the day, or None if no tower log answered."""
    total = None
    for field in FIELD_TOWERS:
        try:
            with urllib.request.urlopen("http://%s:7000/api/day-log?name=%s%%20Tower&date=%s" % (host, field, day), timeout=20) as r:
                body = r.read()
                if "html" in r.headers.get("Content-Type", ""):
                    continue
        except (urllib.error.URLError, OSError):
            continue
        total = (total or 0) + body.count(FIELD_MARK)
    return total


def refresh():
    subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, "greenie_post.py"), "--refresh"],
                   timeout=300, capture_output=True)


def run(script, *args):
    try:
        subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, script), *args], timeout=300, capture_output=True)
    except (subprocess.SubprocessError, OSError):
        pass


def weekly_due(now):
    """Sunday from 20:00, once per ISO week."""
    week = now.strftime("%G-W%V")
    if now.weekday() != 6 or now.hour < 20:
        return None
    try:
        import json
        if json.load(open(WEEK_FILE, encoding="utf-8")).get("last") == week:
            return None
    except (OSError, ValueError):
        pass
    return week


def main():
    seen, field_seen = {}, {}
    last_pass, pending = 0.0, False
    card_due = []  # when each held wave-off / bolter card can post
    last_hour = ""
    day = dt.date.today().isoformat()
    while True:
        today = dt.date.today().isoformat()
        if today != day:  # a new day: start counting again
            day, seen, field_seen = today, {}, {}
        fresh = False
        for rig, host in RIGS:
            n = count(host, day)
            if n is None:
                continue
            if rig in seen and n > seen[rig]:
                fresh = True
            seen[rig] = n
        if fresh:
            time.sleep(SETTLE_S)
            try:
                refresh()
            except (subprocess.SubprocessError, OSError):
                pass
            last_pass, pending = time.time(), True
            card_due.append(last_pass + CARD_S)
        if card_due and time.time() >= card_due[0]:
            card_due = [t for t in card_due if t > time.time()]
            try:
                refresh()  # post the wave-off / bolter cards whose hold (pass_cards.held) is over
            except (subprocess.SubprocessError, OSError):
                pass
        if pending and time.time() - last_pass >= MARSHAL_S:
            # (the recovery summary post to the Trap house was dropped 2026-11-06, operator: not needed)
            try:
                refresh()  # once more when the recovery is quiet: picks up a pilot name DCS has corrected
            except (subprocess.SubprocessError, OSError):
                pass
            run("marshal_card.py", "--post-new")  # a Marshal card for each finished approach
            pending = False
        field_fresh = False
        for rig, host in FIELD_RIGS:
            n = field_count(host, day)
            if n is None:
                continue
            if rig in field_seen and n > field_seen[rig]:
                field_fresh = True
            field_seen[rig] = n
        if field_fresh:
            time.sleep(SETTLE_S)
            run("field_card.py", "--post", day)  # skips what it already posted
        week = weekly_due(dt.datetime.now())
        if week:
            import json
            json.dump({"last": week}, open(WEEK_FILE, "w", encoding="utf-8"))  # first, so a failed post is not retried every 15 s
            run("marshal_report.py", "--post")  # how Marshal worked this week
            # (the pattern report was dropped 2026-12-17, operator)
        hour = dt.datetime.now().strftime("%Y-%m-%d-%H")
        if hour != last_hour:  # once an hour (and at start-up): the weekly and monthly reports, each one message edited in place
            last_hour = hour
            # (the 7-day weekly report was dropped 2026-12-06, operator: only the past-30-day report)
            run("weekly_report.py", "--monthly", "--post")  # the rolling 30 days
        time.sleep(POLL_S)


if __name__ == "__main__":
    main()
