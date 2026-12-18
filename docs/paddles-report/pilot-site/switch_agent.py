# -*- coding: utf-8 -*-
"""The dev box's half of "switch a rig's ATC region from the pilot site" (operator 2026-12-17).

Command asks on the site's status page; the request waits on Cloudflare. This script, run every minute by the task
"Readback Region Switch", calls OUT to the site, collects any request, and carries it out through the launcher on the
LAN (stop the regions running on that rig, start the one asked for). Nothing calls in: the site cannot reach the LAN.

Each run:
  1. reads the fleet from this box's launcher and works out, per rig, what is running and who is flying;
  2. tells the site (only when that changed, or every few minutes as a heartbeat) and receives the requests to do;
  3. does them, one at a time, and reports the outcome.

Safeguards here, on top of the site's: only the rigs and regions below; never this box; a request made while no
squadron pilot was flying is refused if one is flying now (the site makes command confirm when pilots are up).

Run:  python -I switch_agent.py [--dry-run] [--once-verbose]
      PILOT_SITE_URL / PILOT_SITE_AGENT_KEY override the site and key (local tests).
"""
import datetime as dt
import hashlib
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

LAUNCHER = "http://127.0.0.1:7000"
SITE = os.environ.get("PILOT_SITE_URL", "https://vmfa225-pilots.pages.dev")
KEY_FILE = os.path.join(os.path.expanduser("~"), "readback-pilot-site-agent.txt")
ROSTER = os.path.join(os.path.expanduser("~"), "readback-pilots.csv")
DATA = r"C:\Users\afhin\OneDrive\Desktop\SKYEYE ATC Dev\Reports\_data"
LOG = os.path.join(DATA, "pilot-site-switch.log")
SEEN = os.path.join(DATA, "pilot-site-switch-state.json")
REGIONS = ("caucasus", "kola", "pg", "syria", "germany", "iraq")   # the launcher's regionBats
HEARTBEAT_S = 240   # tell the site we are alive at least this often (it refuses requests after 10 minutes of silence)
SETTLE_S = 60       # after a start, how long the roles get before they are counted
DRY = "--dry-run" in sys.argv


def log(msg):
    line = "%s %s%s" % (dt.datetime.now().strftime("%Y-%m-%d %H:%M:%S"), "[dry run] " if DRY else "", msg)
    if "--once-verbose" in sys.argv:
        print(line)
    try:
        old = open(LOG, encoding="utf-8", errors="replace").read()[-60000:] if os.path.exists(LOG) else ""
        open(LOG, "w", encoding="utf-8").write(old + line + "\n")
    except OSError:
        pass


def call(url, body=None, headers=None, method=None, timeout=45):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method or ("POST" if data is not None else "GET"),
                                 headers=dict({"Content-Type": "application/json", "User-Agent": "readback-switch-agent"}, **(headers or {})))
    with urllib.request.urlopen(req, timeout=timeout) as r:
        text = r.read().decode("utf-8", "replace")
    try:
        return json.loads(text)
    except ValueError:
        return text


def roster():
    out = []
    if os.path.exists(ROSTER):
        import csv
        for r in csv.reader(open(ROSTER, encoding="utf-8-sig", newline="")):
            r = [x.strip() for x in r] + ["", "", "", ""]
            if r[0].lower() != "callsign" and r[0] and r[3].lower() != "ignore":
                out.append((r[0].lower(), r[1].lower()))
    return out


def read_state():
    """{rig: {label, online, current, regions, flying}} for every rig but this box."""
    known = roster()
    rigs = {}
    for r in call(LAUNCHER + "/api/fleet"):
        if r.get("self"):
            continue
        online = bool(r.get("hostUp") and r.get("launcherUp"))
        running = r.get("running") or []
        regions = []
        if online:
            try:
                have = {x.get("region") for x in call(LAUNCHER + "/rig/%s/api/roles" % r["name"])}
                regions = [x for x in REGIONS if x in have]
            except Exception:
                pass
        callsigns = [(c.get("callsign") or "") for c in ((r.get("air") or {}).get("contacts") or [])]
        flying = sorted({c for c in callsigns if any(cs in c.lower() or (nm and nm in c.lower()) for cs, nm in known)})
        rigs[r["name"]] = {"label": r.get("label") or r["name"], "online": online, "current": sorted({x.get("region") for x in running if x.get("region")}),
                           "running": len(running), "regions": regions, "flying": flying}
    return rigs


def sync(key, rigs=None, results=None):
    body = {}
    if rigs is not None:
        body["state"] = {"at": int(time.time()), "rigs": rigs}
    if results:
        body["results"] = results
    return call(SITE + "/api/agent/sync", body, {"Authorization": "Bearer " + key}).get("todo") or []


def launcher_post(rig, path, region):
    if DRY:
        log("would POST /rig/%s%s?region=%s" % (rig, path, region))
        return {}
    return call(LAUNCHER + "/rig/%s%s?region=%s" % (rig, path, urllib.parse.quote(region)), body={}, timeout=90)


def carry_out(req):
    """(ok, message) for one request."""
    rig, region = req.get("rig"), req.get("region")
    rigs = read_state()
    now = rigs.get(rig)
    if not now or region not in REGIONS:
        return False, "Refused: unknown server or region."
    if not now["online"]:
        return False, "%s is offline." % now["label"]
    if region not in now["regions"]:
        return False, "%s has no %s roles." % (now["label"], region)
    if now["flying"] and not req.get("confirmed"):
        return False, "Refused: %s took off on %s after the request was made. Ask again and confirm." % (", ".join(now["flying"]), now["label"])
    stopped = []
    try:
        for cur in now["current"]:
            if cur != region:
                res = launcher_post(rig, "/api/stop-region", cur)
                stopped.append("%s (%s roles)" % (cur, res.get("killed", "?") if isinstance(res, dict) else "?"))
        if not DRY:
            time.sleep(5)
        try:
            launcher_post(rig, "/api/start-region", region)
        except urllib.error.HTTPError as e:
            if e.code != 409:   # 409 = every role of that region is already running
                raise
    except Exception as e:
        return False, "Stopped %s; then the launcher failed: %s" % (", ".join(stopped) or "nothing", str(e)[:150])
    if DRY:
        return True, "Dry run: would stop %s and start %s." % (", ".join(now["current"]) or "nothing", region)
    time.sleep(SETTLE_S)
    after = read_state().get(rig) or {}
    ok = after.get("current") == [region] and after.get("running", 0) > 0
    return ok, "Stopped %s. Started %s: %d roles running after a minute%s." % (
        ", ".join(stopped) or "nothing", region, after.get("running", 0), "" if ok else " (still running: %s)" % ", ".join(after.get("current") or ["nothing"]))


def main():
    key = os.environ.get("PILOT_SITE_AGENT_KEY") or (open(KEY_FILE, encoding="utf-8-sig").read().strip() if os.path.exists(KEY_FILE) else "")
    if not key:
        log("no agent key (%s): nothing done" % KEY_FILE)
        return 1
    try:
        rigs = read_state()
    except Exception as e:
        log("launcher not answering: %s" % str(e)[:150])
        return 1
    mark = hashlib.sha256(json.dumps(rigs, sort_keys=True).encode()).hexdigest()
    seen = {}
    try:
        seen = json.load(open(SEEN, encoding="utf-8"))
    except (OSError, ValueError):
        pass
    tell = seen.get("mark") != mark or time.time() - seen.get("at", 0) > HEARTBEAT_S or seen.get("site") != SITE
    try:
        todo = sync(key, rigs if tell else None)
    except Exception as e:
        log("site not answering: %s" % str(e)[:150])
        return 1
    if tell:
        json.dump({"mark": mark, "at": time.time(), "site": SITE}, open(SEEN, "w", encoding="utf-8"))
    for req in todo:
        log("request %s: %s -> %s, by %s" % (req.get("id"), req.get("label"), req.get("region"), req.get("by")))
        ok, message = carry_out(req)
        log("  %s: %s" % ("done" if ok else "FAILED", message))
        try:
            sync(key, read_state(), [{"id": req.get("id"), "ok": ok, "message": message}])
        except Exception as e:
            log("  could not report: %s" % str(e)[:150])
    return 0


if __name__ == "__main__":
    sys.exit(main())
