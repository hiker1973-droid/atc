# -*- coding: utf-8 -*-
"""Training recommendations for one pilot (operator 2026-12-18: "make a training recommendation tab", pilots see it
too). Fixed rules over the pilot's own record, no guessing: every item names the numbers that raised it, and an item
only appears when the record supports it. Suggestions only; the LSO decides.

recommend(...) -> [item], most important first. An item is a dict:
  key       what it is about ("groove:high", "pattern:45", "cq:night" ...), for the squadron roll-up
  title     short heading
  evidence  what the record shows (html)
  drill     what to work on (html)
  trend     None or (label, colour, note): the fault in the newest half of the window against the older half
The thresholds are below; they are my picks, not squadron policy.
"""
import collections
import datetime as dt
import html
import statistics

import greenie_post as gp
import pass_cards as pc
import pilot_report as pr
import pilot_stats as ps

WINDOW = 10          # graded passes the groove and result rules look at
PAT_WINDOW = 10      # Case I patterns the pattern rules look at
FAULT_MIN = 3        # a groove fault on at least this many passes (not counting "a little")...
FAULT_ANY = 5        # ...or on this many counting "a little" ones
PAT_MIN = 3          # patterns needed before a pattern number is judged
BOLTER_MIN, WO_MIN = 3, 2   # in the last WINDOW passes
MARSHAL_MIN = 2      # wrong readbacks in the period
SHOW = 3             # items a pilot sees first; the rest are listed under "Also noted"

esc = lambda s: html.escape(str(s))
ON_SPEED = ps.HORNET_ON_SPEED_AOA

GROOVE = {
    "high": ("High in the groove",
             {"X": "Start the groove on glideslope: be at 370-400 ft at the 45 and roll out with a centred ball.",
              "IM": "Catch a rising ball early in the middle: a small power reduction, then add it straight back as the ball settles.",
              "IC": "In close, fix high with a small, quick power reduction and re-add at once. No nose-down and no big power off: that turns into a bolter or a hard ramp strike.",
              "AR": "Fly the ball all the way to touchdown. High at the ramp is the classic bolter: do not ease power or push the nose at the ramp."},
             "Correct with small power changes and take each correction back off; hold on-speed AoA throughout."),
    "low": ("Low in the groove",
            {"X": "Low at the start usually comes from the 45 or the turn: check the 90 (450-500 ft) and 45 (370-400 ft) heights.",
             "IM": "Fix low with power, early: add a little, then take it back off as the ball rises.",
             "IC": "A low ball in close needs power at once. Never pull the nose up to fix low: power first, nose to keep on-speed.",
             "AR": "Low at the ramp is the most dangerous fault. If the ball is going low in close, add power immediately; never take power off at the ramp."},
            "Low is always fixed with power, never with the nose alone."),
    "lined up left": ("Lineup left",
                      {"X": "A lined-up-left start comes from the turn: rolling out short of the centreline (an undershoot), often from a wide abeam or a shallow turn from the 90. Check the abeam distance (1.0-1.5 nm) and keep the turn going until you are on centreline.",
                       "IM": "Scan lineup every cycle: meatball, lineup, AoA. Small, early corrections.",
                       "IC": "The landing area keeps moving right as the ship sails, so the jet drifts left unless you keep correcting: small, steady corrections to the right, wings level before the ramp. Fly the landing-area centreline, not the ship's bow.",
                       "AR": "Do not make a lineup correction at the ramp: get lined up by the middle of the groove and keep it."},
                      "Keep lineup in the scan all the way to touchdown."),
    "lined up right": ("Lineup right",
                       {"X": "A lined-up-right start comes from the turn: overshooting the centreline out of the 90, often from a close abeam or a late, hard turn. Check the abeam distance (1.0-1.5 nm) and start the turn on time.",
                        "IM": "Scan lineup every cycle: meatball, lineup, AoA. Small, early corrections.",
                        "IC": "In close, correct lineup with small bank changes and level the wings before the ramp. Lined up right in close is often an over-correction for the deck's drift: smaller inputs, sooner.",
                        "AR": "Do not make a lineup correction at the ramp: get lined up by the middle of the groove and keep it."},
                       "Keep lineup in the scan all the way to touchdown."),
    "fast": ("Fast in the groove",
             {k: "Fly on-speed AoA (%.1f&deg;, the green donut). Trim on-speed by the 90 and hold it with power. Fast often follows a nose-down to fix high: fix high with power instead." % ON_SPEED for k in ("X", "IM", "IC", "AR")},
             ""),
    "slow": ("Slow in the groove",
             {k: "Fly on-speed AoA (%.1f&deg;, the green donut). Slow often follows a nose-up to fix low: fix low with power, keep the donut." % ON_SPEED for k in ("X", "IM", "IC", "AR")},
             ""),
}
WHERE_ORDER = ("X", "IM", "IC", "AR")
WHERE_WORDS = {"X": "at the start", "IM": "in the middle", "IC": "in close", "AR": "at the ramp"}

PATTERN = {
    "initial": ("Initial altitude", "Arrive at the initial at 800 ft, trimmed level, 3 nm astern."),
    "break": ("Break altitude", "Hold 800 ft through the break: trim level first and fly the break turn level."),
    "abeam_ft": ("Abeam altitude", "Be at 600 ft by the abeam position: start down once wings-level downwind, not before."),
    "abeam_nm": ("Abeam distance", "Abeam distance is set by the break turn: a harder break puts you closer, a softer one wider. Aim for 1.0-1.5 nm."),
    "90": ("Height at the 90", "Be at 450-500 ft at the 90, on-speed, with a steady rate of descent around the turn."),
    "45": ("Height at the 45", "Be at 370-400 ft at the 45: that is what puts a centred ball in front of you at the start of the groove."),
    "groove": ("Groove length", "Groove time comes from the abeam distance and the turn from the 180: a long groove means wide abeam or rolling out early; a short one means close abeam or overshooting. Aim for 15-18 s."),
}


def _trend(hits):
    """hits: a True/False per pass, oldest first. Newest half against the older half."""
    if len(hits) < 6:
        return None
    half = len(hits) // 2
    old, new = hits[:len(hits) - half], hits[len(hits) - half:]
    a, b = sum(old) / float(len(old)), sum(new) / float(len(new))
    note = "last %d: %d &middot; %d before: %d" % (len(new), sum(new), len(old), sum(old))
    if b < a:
        return ("Improving", "#3fb950", note)
    if b > a:
        return ("Getting worse", "#f85149", note)
    return ("No change", "#8b949e", note)


def _faults(p):
    """{(word, where): "full" | "little"} for one pass's LSO comment."""
    out = {}
    for m in pc.REMARK_RE.finditer(p.get("comments") or ""):
        key = (pc.WORDS[m.group(3)], m.group(6))
        little = bool(m.group(2)) and not (m.group(1) or m.group(5))
        if out.get(key) != "full":
            out[key] = "little" if little else "full"
    return out


def recommend(plist, now, mrecs=(), mcount=None, cfg=None):
    mcount = mcount or {}
    cfg = cfg or ps.cq_config()
    items = []
    if not plist:
        return items
    ago = (now.date() - plist[-1]["t"].date()).days

    # ---- currency first: a pilot who has not flown in QUAL_DAYS days requalifies before anything else
    if ago > pr.QUAL_DAYS:
        items.append({"key": "qual", "rank": 0, "title": "Requalify at the boat",
                      "evidence": "Last pass %s, %d days ago (more than %d days: <b>NEEDS QUAL</b>)." % (plist[-1]["t"].strftime("%d %b %Y"), ago, pr.QUAL_DAYS),
                      "drill": "Fly day Case I passes with an LSO on Paddles before night or Case III work. Start with a clean pattern: 800 ft break, 600 ft abeam at 1.0-1.5 nm, 450-500 ft at the 90.",
                      "trend": None})

    # ---- the groove: LSO remarks over the last WINDOW graded passes
    graded = [p for p in plist if (p.get("comments") or "").strip() and not p.get("manual")][-WINDOW:]
    per = [_faults(p) for p in graded]
    for word, (title, where_drill, general) in GROOVE.items():
        hit = [any(k[0] == word for k in f) for f in per]
        full = sum(1 for f in per if any(k[0] == word and v == "full" for k, v in f.items()))
        if not (full >= FAULT_MIN or sum(hit) >= FAULT_ANY):
            continue
        where = collections.Counter(k[1] for f in per for k in f if k[0] == word)
        main = max(where, key=lambda w: (where[w], WHERE_ORDER.index(w)))
        very = sum(1 for p in graded for m in pc.REMARK_RE.finditer(p.get("comments") or "") if pc.WORDS[m.group(3)] == word and (m.group(1) or m.group(5)))
        rank = 1 if word == "low" and main in ("IC", "AR") else 2   # low in close is the safety item; the rest go by how often
        items.append({"key": "groove:" + word, "rank": rank, "share": sum(hit) / float(len(graded)), "title": "%s, mostly %s" % (title, WHERE_WORDS[main]),
                      "evidence": "LSO called it on <b>%d of the last %d graded passes</b> (%s)%s." % (
                          sum(hit), len(graded), ", ".join("%s %d" % (WHERE_WORDS[w], where[w]) for w in WHERE_ORDER if where[w]),
                          ("; %d of them VERY" % very) if very else ""),
                      "drill": where_drill[main] + ((" " + general) if general else ""),
                      "trend": _trend(hit)})

    # ---- results: bolters and wave-offs over the last WINDOW passes
    last = plist[-WINDOW:]
    for outcome, need, key, title, drill in (
            ("bolter", BOLTER_MIN, "result:bolter", "Bolters",
             "Fly the ball to touchdown and go to full power on touchdown; no power reduction or nose-down at the ramp. Most bolters follow a high ball in close or at the ramp: check the groove items."),
            ("wave off", WO_MIN, "result:wo", "Wave-offs",
             "Get stable earlier: on glideslope, on lineup and on-speed by the middle of the groove. Most wave-offs follow an unsettled start or an overshoot out of the 90.")):
        hit = [p["outcome"] == outcome for p in last]
        if sum(hit) >= need:
            items.append({"key": key, "rank": 2, "share": sum(hit) / float(len(last)), "title": title,
                          "evidence": "<b>%d of the last %d passes</b> were %ss." % (sum(hit), len(last), outcome.replace("wave off", "wave-off")),
                          "drill": drill, "trend": _trend(hit)})

    # ---- the Case I pattern against the kneeboard
    pat = pr.flown([p for p in plist if not p.get("manual")])[-PAT_WINDOW:]
    for k, i, key, fmt, name, target in pr.PAT_COLS:
        vals = [(p, pr.pat_value(p, k, i)) for p in pat]
        vals = [(p, v) for p, v in vals if v is not None]
        if len(vals) < PAT_MIN:
            continue
        lo, hi, slack = pr.PAT_LIMITS[key]
        out = [v < lo - slack or v > hi + slack for _, v in vals]
        if sum(out) * 2 < len(vals):
            continue
        med = statistics.median(v for _, v in vals)
        unit = target.split(" ")[-1]
        side = "above" if med > hi else "below" if med < lo else "around"
        title, drill = PATTERN[key]
        items.append({"key": "pattern:" + key, "rank": 3, "share": sum(out) / float(len(vals)), "title": title,
                      "evidence": "Outside the kneeboard on <b>%d of the last %d patterns</b>: median %s %s, %s the %s target." % (
                          sum(out), len(vals), fmt % med, unit, side, esc(target)),
                      "drill": drill, "trend": _trend(out)})

    # ---- carrier qualification still to do
    d, n = ps.cq_progress(plist, cfg)
    if d < cfg["day"]:
        items.append({"key": "cq:day", "rank": 4, "title": "Day CQ to finish",
                      "evidence": "%d of %d day traps since %s." % (d, cfg["day"], dt.date.fromisoformat(cfg["since"]).strftime("%d %b %Y")),
                      "drill": "Fly day Case I recoveries until the %d day traps are in." % cfg["day"], "trend": None})
    elif n < cfg["night"]:
        items.append({"key": "cq:night", "rank": 4, "title": "Night CQ to finish",
                      "evidence": "Day CQ complete; %d of %d Case III (night) traps." % (n, cfg["night"]),
                      "drill": "Fly Case III recoveries: check in with Marshal, hold, commence on time and fly the approach to a trap.", "trend": None})

    # ---- Marshal radio work
    wrong = mcount.get("Marshal: readback wrong", 0)
    if wrong >= MARSHAL_MIN:
        right = mcount.get("Marshal: readback correct", 0)
        items.append({"key": "marshal:readback", "rank": 5, "title": "Marshal readbacks",
                      "evidence": "<b>%d wrong</b> and %d correct readbacks to Marshal in the past 30 days." % (wrong, right),
                      "drill": "Read back the full Marshal instruction: radial, DME, angels, expected approach time and altimeter. The SkyEye Comms Packet has the exact phrasing.",
                      "trend": None})
    nomom = mcount.get("Marshal: check-in without marking mom's", 0)
    if nomom >= MARSHAL_MIN:
        items.append({"key": "marshal:mom", "rank": 5, "title": "Marshal check-in",
                      "evidence": "Checked in without marking mom's <b>%d times</b> in %d check-ins." % (nomom, len(mrecs)),
                      "drill": "Give the check-in in full: callsign, position from mother (\"marking mom's\" radial and DME), angels, state.", "trend": None})

    items.sort(key=lambda x: (x["rank"], -x.get("share", 0)))
    return items


def item_html(it, n):
    tr = it["trend"]
    return """<div class="rec"><div class="rh"><span class="rn">%d</span><b>%s</b>%s</div>
<div class="re"><span class="rl">What the record shows</span>%s</div><div class="rd"><span class="rl">Work on</span>%s</div></div>""" % (
        n, esc(it["title"]), ('<span class="rt" style="color:%s">%s <i>%s</i></span>' % (tr[1], tr[0], tr[2])) if tr else "", it["evidence"], it["drill"])


def tab_html(items):
    head = '<p class="m" style="margin-top:0">Suggested focus areas from your own passes, LSO grades and Marshal log. They come from fixed rules: each one shows the numbers that raised it. <b>Suggestions only: the LSO decides.</b></p>'
    if not items:
        return head + "<div class='rec'><b>Nothing flagged.</b> No fault turns up often enough in your last %d graded passes or %d patterns to make a focus area. Keep it up.</div>" % (WINDOW, PAT_WINDOW)
    top, rest = items[:SHOW], items[SHOW:]
    out = [head] + [item_html(it, i + 1) for i, it in enumerate(top)]
    if rest:
        out.append("<h2>Also noted</h2><ul class='pts'>%s</ul>" % "".join("<li><b>%s</b>: %s</li>" % (esc(it["title"]), it["evidence"]) for it in rest))
    out.append("<p class='m'>Groove items look at the last %d graded passes, pattern items at the last %d Case I patterns. A fault counts when the LSO called it on %d passes, or on %d including the &ldquo;a little&rdquo; ones. Trend compares the newer half of those passes with the older half.</p>" % (
        WINDOW, PAT_WINDOW, FAULT_MIN, FAULT_ANY))
    return "".join(out)


CSS = """.rec{background:var(--panel,#161b22);border:1px solid #30363d;border-radius:8px;padding:12px 14px;margin:10px 0}
.rh{display:flex;align-items:center;gap:10px;flex-wrap:wrap;font-size:16px}.rn{background:#1f6feb;color:#fff;border-radius:50%;width:24px;height:24px;display:inline-flex;align-items:center;justify-content:center;font-weight:700;font-size:13px}
.rt{margin-left:auto;font-size:12.5px;font-weight:700}.rt i{font-weight:400;color:#8b949e;font-style:normal;margin-left:6px}
.re,.rd{margin-top:7px;font-size:14px;line-height:1.45}.rl{display:block;font-size:11px;text-transform:uppercase;letter-spacing:.4px;color:#8b949e;margin-bottom:2px}"""
