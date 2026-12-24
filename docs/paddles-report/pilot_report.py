# -*- coding: utf-8 -*-
"""One pilot's report, as a PDF to review with them (operator 2026-12-17: individual pilot reports that can be reviewed).

Everything comes from data already on the dev box: the passes the greenie board draws (greenie_post.load_passes),
the Paddles track / pattern / context lines, the Marshal day-logs (Reports\\_data\\marshal), the nightly health
logs of every role (Reports\\_data\\health: field landings) and the nightly pilot stats
(Reports\\_data\\pilots: flight time). Nothing is fetched from the rigs and nothing is posted.

Run:  python -I -B docs/paddles-report/pilot_report.py Jedi [--days 30] [--sample]
      -> Reports\\YYYY-MM\\YYYY-MM-DD Pilot Report - Jedi.pdf
"""
import base64
import collections
import datetime as dt
import html
import json
import os
import re
import statistics
import subprocess
import sys
import tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import greenie_post as gp  # noqa: E402
import marshal_card as mc  # noqa: E402
import marshal_report as mr  # noqa: E402
import pass_cards as pc  # noqa: E402
import pilot_stats as ps  # noqa: E402
from build_paddles_report import PAT_LIMITS  # noqa: E402

HEALTH = os.path.join(gp.REPORTS, "_data", "health")
PILOTS = os.path.join(gp.REPORTS, "_data", "pilots")
FIELDS = {"ugks": "Senaki", "ug5x": "Kobuleti", "ugsb": "Batumi", "ugko": "Kutaisi", "ugtb": "Tbilisi", "xrmf": "Mozdok"}
SEGS = (("X", "At the start"), ("IM", "In the middle"), ("IC", "In close"), ("AR", "At the ramp"))
PAT_COLS = (("initial", 0, "initial", "%d", "Initial", "800 ft"), ("break", 0, "break", "%d", "Break", "800 ft"),
            ("abeam", 0, "abeam_nm", "%.1f", "Abeam", "1.0-1.5 nm"), ("abeam", 1, "abeam_ft", "%d", "Abeam", "600 ft"),
            ("90", 0, "90", "%d", "The 90", "450-500 ft"), ("45", 0, "45", "%d", "The 45", "370-400 ft"),
            ("groove", 0, "groove", "%.0f", "Groove", "15-18 s"))
RESULT = {"trap": "Trap", "bolter": "Bolter", "wave off": "Wave-off"}


# The assessment at the head of the report (operator 2026-12-17: "a summary in the beginning of pass / needs work or fail").
# Each line is rated on the period's passes; the overall rating is the worst line. (pass at or above, fail below) for the
# first two; cut passes are rated as a share of the passes (operator 2026-12-17: "change the cut rule to a share of
# passes"): under CUT_SHARE[0] percent is a pass, over CUT_SHARE[1] is a fail. Fewer than MIN_PASSES passes: not assessed.
STANDARD = {"avg": (2.8, 2.5), "boarding": (75.0, 60.0)}
CUT_SHARE = (5.0, 15.0)
AVG_LAST = 10
MIN_PASSES = 1
# No pass in the past QUAL_DAYS days: the rating is NEEDS QUAL whatever the lines say (operator 2026-12-18: "if no
# passes in past 30 days say needs qual (yellow box)"). Shown as a filled yellow box, see box_style.
QUAL_DAYS = 30
RATING = {"PASS": "#1f6b00", "NEEDS WORK": "#d4600a", "FAIL": "#b3261e", "NEEDS QUAL": "#8a6d00", "NOT ASSESSED": "#555"}


def box_style(overall, colours):
    """Inline style for the overall rating box: NEEDS QUAL is a filled yellow box, the rest a coloured outline."""
    if overall == "NEEDS QUAL":
        return "border-color:#e8b400;background:#ffd633;color:#1a1a1a"
    return "border-color:%s;color:%s" % (colours[overall], colours[overall])


def assess(recent):
    """(overall rating, [(measure, standard, result, rating)]) for the period's passes."""
    st = ps.stats(recent)
    cuts = sum(1 for p in recent if gp.board_key(p) == "C")
    band = lambda v, key: "PASS" if v >= STANDARD[key][0] else "NEEDS WORK" if v >= STANDARD[key][1] else "FAIL"
    rows = []
    # The grade average looks at the latest AVG_LAST passes only (operator 2026-12-17: "for grade average only use past
    # 10 traps"), so old passes stop counting against a pilot who has improved.
    last = [x for x in (gp.points(p) for p in recent) if x is not None][-AVG_LAST:]
    if last:
        avg = statistics.mean(last)
        rows.append(("Grade average, last %d passes" % len(last), "%.1f or better (fail below %.1f)" % STANDARD["avg"], "%.1f" % avg, band(round(avg, 1), "avg")))
    # The boarding rate looks at the latest ps.BOARD_LAST attempts (traps and bolters) only (operator 2026-12-23).
    if st["board_last"] is not None:
        rows.append(("Boarding rate, last %d attempt%s" % (st["board_of"], "" if st["board_of"] == 1 else "s"), "%d%% or better (fail below %d%%)" % STANDARD["boarding"],
                     "%.0f%% (%d of %d)" % (st["board_last"], st["board_traps"], st["board_of"]), band(round(st["board_last"]), "boarding")))
    share = 100.0 * cuts / st["n"] if st["n"] else 0.0
    rows.append(("Cut passes", "Under %d%% of passes (fail above %d%%)" % CUT_SHARE, "%d of %d (%.0f%%)" % (cuts, st["n"], share),
                 "PASS" if share < CUT_SHARE[0] else "NEEDS WORK" if share <= CUT_SHARE[1] else "FAIL"))
    if st["n"] < MIN_PASSES:
        return "NOT ASSESSED", rows
    newest = max(p["t"] for p in recent)
    if newest < dt.datetime.now(newest.tzinfo) - dt.timedelta(days=QUAL_DAYS):
        return "NEEDS QUAL", rows
    order = ["PASS", "NEEDS WORK", "FAIL"]
    return max((r[3] for r in rows), key=order.index), rows


def esc(s):
    return html.escape(str(s))


def find_pilot(want):
    """(roster key, label, the ways the radio hears them) for the pilot whose callsign, name or label matches."""
    w = want.lower()
    for cs, label, _, aliases in gp.roster():
        if w == cs or w in label.lower() or w in aliases:
            return cs, label, aliases
    raise SystemExit("no roster pilot matches %r" % want)


def speaker_re(cs):
    """Matches the pilot's callsign as Whisper writes it ("Raider 302", "reader 3 0 2", "Raider 3-0-2")."""
    word, _, num = cs.partition(" ")
    words = {"raider": "raider|reader|rader|radar|rider", "venom": "venom|venum|vennom"}.get(word, re.escape(word))
    return re.compile(r"\b(?:%s)\W{0,2}%s\b" % (words, r"\W?".join(num)), re.I)


# ---------------------------------------------------------------- data

def health_lines(needle):
    """(day, rig, role file, record) for every health-log line that mentions the pilot's number."""
    for day in sorted(os.listdir(HEALTH)) if os.path.isdir(HEALTH) else []:
        folder = os.path.join(HEALTH, day)
        if not os.path.isdir(folder):
            continue
        for f in sorted(os.listdir(folder)):
            if not f.endswith(".log"):
                continue
            rig, _, role = f[:-4].partition(" ")
            with open(os.path.join(folder, f), encoding="utf-8", errors="replace") as fh:
                for line in fh:
                    if needle not in line:
                        continue
                    try:
                        o = json.loads(line)
                        o["_t"] = dt.datetime.fromisoformat(o["time"])
                    except (ValueError, KeyError):
                        continue
                    yield day, rig, role, o


def radio_and_field(cs):
    """Field landings and radio calls from the health logs.
    -> ([field landing], {controller: [heard, missed]}, [(time, rig, controller, what was heard)])"""
    who = speaker_re(cs)
    landings, counts, misses, seen = [], collections.defaultdict(lambda: [0, 0]), [], set()
    for day, rig, role, o in health_lines(cs.split(" ")[-1]):
        msg, mine = o.get("message", ""), (o.get("callsign") or "").lower() == cs
        text = o.get("text") or o.get("raw") or ""
        key = (rig, o["time"], msg, text)
        if key in seen:
            continue
        seen.add(key)
        field = FIELDS.get(role.replace("atc-", ""))
        if msg == "Approach graded" and mine:
            m = re.match(r".+? \((.+?)\): rwy (\S+) (.+?), grade (.+?)(?:,|;)", o.get("summary", ""))
            td = re.search(r"touched (\d+) m past the threshold, ([+-]?\d+) m right, (\d+) fpm", o.get("summary", ""))
            if m:
                landings.append({"t": o["_t"], "rig": rig, "field": field or role, "runway": m.group(2), "outcome": m.group(3),
                                 "grade": m.group(4), "td": td.groups() if td else None})
            continue
        said = bool(who.search(text))
        if msg in ("Command heard", "Command intent miss") and said:
            ctl = re.sub(r"(?<=[A-Za-z])-|-(?=[A-Za-z])", " ", o.get("channel") or "Command")
            counts[ctl][1 if msg.endswith("miss") else 0] += 1
            if msg.endswith("miss"):
                misses.append((o["_t"], rig, ctl, text))
        elif msg in ("Marshal heard", "Deckboss heard") and said:
            counts[msg.split(" ")[0]][0] += 1
        elif msg == "Marshal intent miss" and (mine or said):
            counts["Marshal"][1] += 1
            misses.append((o["_t"], rig, "Marshal", text))
        elif field and msg == "ATC request" and mine:
            counts[field + " Tower"][0] += 1
        elif field and msg.startswith("intent miss") and (mine or said):
            counts[field + " Tower"][0] += 1  # the towers log a miss instead of a request, so it counts as a call too
            counts[field + " Tower"][1] += 1
            misses.append((o["_t"], rig, field + " Tower", text))
    return sorted(landings, key=lambda x: x["t"]), counts, sorted(misses)


def flight_time(name, since):
    """(hours, sorties, days flown) from the nightly pilot stats (DCSServerBot), for days on or after `since`."""
    hours = sorties = days = 0
    for f in sorted(os.listdir(PILOTS)) if os.path.isdir(PILOTS) else []:
        m = re.match(r"(\d{4}-\d{2}-\d{2})\.json$", f)
        if not m or m.group(1) < since.isoformat():
            continue
        try:
            d = json.load(open(os.path.join(PILOTS, f), encoding="utf-8"))
        except ValueError:
            continue
        for p in (d.get("day") or {}).get("pilots") or []:
            if name.lower() in (p.get("name") or "").lower():
                hours += p.get("hours") or 0
                sorties += p.get("sorties") or 0
                days += 1
    return hours, sorties, days


def last_health_day():
    days = [d for d in os.listdir(HEALTH) if re.match(r"\d{4}-\d{2}-\d{2}$", d)] if os.path.isdir(HEALTH) else []
    return max(days) if days else ""


# ---------------------------------------------------------------- pieces of the page

def pill(p, size=""):
    key = gp.board_key(p)
    fill, ink, _ = gp.COLOURS[key]
    txt = str(p["wire"]) if p["outcome"] == "trap" and p.get("wire") else {"B": "B", "WO": "WO", "WOFD": "WO"}.get(key, key)
    ring = " c3" if p.get("case3") else ""
    return '<span class="sq%s%s" style="background:%s;color:%s">%s</span>' % (size, ring, fill, ink, esc(txt))


def grade_text(p):
    key = gp.board_key(p)
    if key == "WOFD":
        return "WO (foul deck)"
    return {"B": "B", "WO": "WO"}.get(key, p.get("grade") or key)


def strip(plist):
    """The pilot's board: every pass, oldest on the left, a month label where the month changes."""
    out, month = [], None
    for p in plist:
        m = p["t"].strftime("%b")
        if m != month:
            out.append('<span class="mo">%s</span>' % m)
            month = m
        out.append(pill(p))
    return "".join(out)


def trend(plist):
    """Grade points pass by pass (dots in the board's colours) with the average of the last five passes as a line."""
    scored = [(p, gp.points(p)) for p in plist if gp.points(p) is not None]
    if len(scored) < 3:
        return ""
    W, H, L, R, T, B = 720, 84, 30, 8, 5, 16
    x = lambda i: L + (W - L - R) * i / max(1, len(scored) - 1)
    y = lambda v: T + (H - T - B) * (1 - v / 5.0)
    s = ['<svg viewBox="0 0 %d %d" width="100%%" xmlns="http://www.w3.org/2000/svg" font-family="Arial">' % (W, H)]
    for v, lab in ((0, "0"), (1, "1"), (2, "2"), (3, "3"), (4, "4"), (5, "5")):
        s.append('<line x1="%d" y1="%.1f" x2="%d" y2="%.1f" stroke="#e3e6ea" stroke-width="1"/>' % (L, y(v), W - R, y(v)))
        s.append('<text x="%d" y="%.1f" font-size="9" fill="#6b7280" text-anchor="end">%s</text>' % (L - 6, y(v) + 3, lab))
    roll = []
    for i in range(len(scored)):
        win = [v for _, v in scored[max(0, i - 4):i + 1]]
        roll.append("%.1f,%.1f" % (x(i), y(sum(win) / len(win))))
    s.append('<polyline points="%s" fill="none" stroke="#000" stroke-width="1.6"/>' % " ".join(roll))
    month = None
    for i, (p, v) in enumerate(scored):
        s.append('<circle cx="%.1f" cy="%.1f" r="3.4" fill="%s" stroke="#fff" stroke-width="0.8"/>' % (x(i), y(v), gp.COLOURS[gp.board_key(p)][0]))
        m = p["t"].strftime("%b")
        if m != month:
            s.append('<text x="%.1f" y="%d" font-size="9" fill="#000">%s</text>' % (x(i) - 3, H - 4, m.upper()))
            month = m
    s.append("</svg>")
    return "".join(s)


def summary_row(label, plist, hrs):
    s = ps.stats(plist)
    f = lambda v, fmt: "-" if v is None else fmt % v
    return "<tr><td class='n'>%s</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>" % (
        esc(label), s["n"], s["traps"], s["bolters"], s["wos"], f(s["boarding"], "%.0f%%"), f(s["avg"], "%.1f"), f(s["three"], "%.0f%%"),
        ("%.1f h / %d sorties" % (hrs[0], hrs[1])) if hrs and hrs[2] else "-")


def lso_faults(plist):
    """Counter of (fault, where) over the passes, in words."""
    c = collections.Counter()
    for p in plist:
        for key in {(pc.WORDS[m.group(3)], pc.WHERE[m.group(6)].split(" (")[0]) for m in pc.REMARK_RE.finditer(p.get("comments") or "")}:
            c[key] += 1
    return c


STRAIGHT_IN_S = 60  # a "groove" this long with no break is a straight-in, not a pattern


def flown(plist):
    """Passes that flew a Case I pattern (a break and a downwind). A Case III approach is a straight-in: Paddles still
    logs an "abeam" and a two-minute "groove" for it, which are not pattern numbers (operator 2026-12-17: "fix the Case
    III passes showing as Case I patterns"). Passes from before Paddles wrote the case (6 Nov 2026) carry no case, so a
    long groove with no break marks those."""
    out = []
    for p in plist:
        pat = p.get("pattern") or {}
        if "abeam" not in pat or p.get("case3") or p.get("case") == "III":
            continue
        groove = pat.get("groove")
        if "break" not in pat and groove and groove[0] > STRAIGHT_IN_S:
            continue
        out.append(p)
    return out


def pat_value(p, k, i):
    v = (p.get("pattern") or {}).get(k)
    return v[i] if v and len(v) > i else None


def pat_cell(v, key, fmt):
    if v is None:
        return "<td class='mu'>-</td>"
    lo, hi, slack = PAT_LIMITS[key]
    return "<td%s>%s</td>" % (" class='bad'" if v < lo - slack or v > hi + slack else "", fmt % v)


def debrief_points(plist, recent, mrecs, mcount):
    """Plain statements of what the numbers show, most common first. No advice: the reviewer adds that."""
    out = []
    tracked = [p for p in recent if (p.get("comments") or "").strip() and not p.get("manual")]
    for (word, where), n in lso_faults(tracked).most_common(3):
        if n >= 2:
            out.append("<b>%s %s</b> on %d of %d graded passes." % (esc(word.capitalize()), esc(where), n, len(tracked)))
    pat = flown(recent)
    for k, i, key, fmt, name, target in PAT_COLS:
        vals = [v for v in (pat_value(p, k, i) for p in pat) if v is not None]
        if len(vals) < 3:
            continue
        lo, hi, slack = PAT_LIMITS[key]
        off = [v for v in vals if v < lo - slack or v > hi + slack]
        if len(off) * 2 >= len(vals):
            med = statistics.median(vals)
            unit = target.split(" ")[-1]
            side = ("above the %s target" if med > hi else "below the %s target" if med < lo else "inside the %s target, but %d under and %d over" % (
                "%s", sum(1 for v in off if v < lo), sum(1 for v in off if v > hi))) % esc(target)
            out.append("<b>%s</b> outside the kneeboard numbers on %d of %d patterns: median %s %s, %s." % (
                esc(name if key != "abeam_nm" else "Abeam distance"), len(off), len(vals), fmt % med, unit, side))
    s_all, s_new = ps.stats(plist), ps.stats(recent)
    if s_new["boarding"] is not None and s_all["boarding"] is not None and s_new["n"] >= 5:
        out.append("<b>Boarding rate</b> %d%% in this period (%d traps, %d bolters); %d%% over all passes." % (
            round(s_new["boarding"]), s_new["traps"], s_new["bolters"], round(s_all["boarding"])))
    wires = collections.Counter(p["wire"] for p in recent if p["outcome"] == "trap" and p.get("wire"))
    if sum(wires.values()) >= 3:
        out.append("<b>Wires</b> this period: %s." % ", ".join("%d-wire x%d" % (w, wires[w]) for w in sorted(wires)))
    if mrecs and mcount.get("Marshal: check-in without marking mom's"):
        out.append("<b>Marshal check-in without marking mom's</b> %d times in %d check-ins." % (
            mcount["Marshal: check-in without marking mom's"], len(mrecs)))
    return out


def seg_cells(plist, seg):
    rows = [p["segs"][seg] for p in plist if seg in (p.get("segs") or {})]
    if not rows:
        return "<td class='mu'>-</td><td class='mu'>-</td><td class='mu'>-</td>", 0
    g, l = statistics.mean(r[0] for r in rows), statistics.mean(r[1] for r in rows)
    aoa = [r[2] for r in rows if len(r) > 2 and r[2]]
    return "<td>%s</td><td>%s</td><td>%s</td>" % (
        "%+.1f&deg; %s" % (g, "high" if g > 0.15 else "low" if g < -0.15 else "on"),
        "%+.1f&deg; %s" % (l, "right" if l > 0.3 else "left" if l < -0.3 else "on"),
        ("%.1f" % statistics.mean(aoa)) if aoa else "-"), len(rows)


def seg_table(recent, logged):
    out = []
    for seg, name in SEGS:
        a, na = seg_cells(recent, seg)
        b, nb = seg_cells(logged, seg)
        if nb:
            out.append("<tr><td class='n'>%s</td>%s<td class='gap'></td>%s</tr>" % (name, a, b))
    n = lambda pl: sum(1 for p in pl if p.get("segs"))
    return "".join(out), n(recent), n(logged)


def card_png(p, label, days, everyone_line=""):
    """The pass card picture for this pass, as the Trap house gets it."""
    tracks = pc.read_logged(days, "Paddles: pass track", "track")
    patterns = pc.read_logged(days, "Paddles: pass pattern", "pattern")
    contexts = pc.read_context(days)
    pts = pc.match(p, tracks)
    coarse = not pts
    if coarse:
        pts = pc.segment_points(p)
    page = pc.card_html(p, label, pts, coarse, pc.match(p, patterns), pc.brc_for(p, patterns), pc.context_for(p, contexts), everyone_line)
    return gp.screenshot(page, 1080, 1760, scale=1)


def to_pdf(page, out):
    for edge in (r"C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe",
                 r"C:\Program Files\Microsoft\Edge\Application\msedge.exe"):
        if os.path.exists(edge):
            break
    else:
        raise RuntimeError("Microsoft Edge was not found")
    with tempfile.TemporaryDirectory() as d:
        src = os.path.join(d, "r.html")
        open(src, "w", encoding="utf-8").write(page)
        subprocess.run([edge, "--headless", "--disable-gpu", "--no-first-run", "--no-pdf-header-footer",
                        "--user-data-dir=" + os.path.join(d, "p"), "--print-to-pdf=" + out,
                        "file:///" + src.replace("\\", "/")], check=True, capture_output=True, timeout=180)


CLASSIFICATION = "UNCLASSIFIED // FOR TRAINING USE ONLY"

# Squadron colours (operator 2026-12-17: "change the report view to our format (blue and yellow), font Arial"): the blue
# and yellow of the pass cards, Arial throughout.
BLUE, YELLOW = "#1f6feb", "#e8b400"

# Military correspondence look (operator 2026-12-17): classification banner and page count on every page, letterhead,
# FROM / TO / SUBJ block, numbered paragraphs, enclosures, serif type, black rules. %(foot)s is the running title.
CSS = """
@page{size:letter;margin:0.7in 0.65in 0.75in;
  @top-center{content:"%(cls)s";font:700 9pt Arial,sans-serif;color:#000;letter-spacing:.5px}
  @bottom-center{content:"%(cls)s";font:700 9pt Arial,sans-serif;color:#000;letter-spacing:.5px}
  @bottom-left{content:"%(foot)s";font:8pt Arial,sans-serif;color:#333;white-space:nowrap;width:30%%}
  @bottom-center{width:40%%;white-space:nowrap}
  @bottom-right{content:"Page " counter(page) " of " counter(pages);font:8pt Arial,sans-serif;color:#333;white-space:nowrap;width:30%%}}
*{box-sizing:border-box}
body{margin:0;font-family:Arial,Helvetica,sans-serif;color:#000;font-size:10pt;line-height:1.25;-webkit-print-color-adjust:exact;print-color-adjust:exact}
.lh{display:flex;align-items:center;gap:14px;border-bottom:4px solid %(yellow)s;padding-bottom:8px}.lh .u1{color:%(blue)s}
.lh img{height:66px}.lh .c{flex:1;text-align:center}.lh .u1{font-size:17pt;font-weight:700;letter-spacing:1.5px}.lh .u2{font-size:11pt;letter-spacing:1px;margin-top:1px}.lh .u3{font-size:9.5pt;letter-spacing:.6px;margin-top:1px}
.lh .r{width:78px;text-align:right}.stamp{display:inline-block;border:2px solid #b3261e;color:#b3261e;font:700 10pt Arial,sans-serif;padding:3px 6px;letter-spacing:1px;transform:rotate(-6deg)}
table.memo{width:100%%;margin:7px 0 3px;border-collapse:collapse}table.memo td{border:0;padding:.5px 0;font-family:Arial,Helvetica,sans-serif;font-size:10pt;vertical-align:top}table.memo td.k{width:68px;font-weight:700}
.rule{border-top:2px solid %(blue)s;margin:6px 0 0}
h2{font-size:10pt;font-weight:700;text-transform:uppercase;margin:6px 0 3px;letter-spacing:.3px;background:%(blue)s;color:#fff;padding:2.5px 8px;border-left:7px solid %(yellow)s}h2.enc{text-align:center;margin-top:0}
p.t{margin:4px 0 4px 22px}
.sec{break-inside:avoid}.pb{break-before:page}
p.m{color:#222;font-size:9pt;margin:4px 0 6px;font-style:italic}
table{border-collapse:collapse;width:100%%}th{font:700 8pt Arial,sans-serif;text-transform:uppercase;color:#000;text-align:left;padding:3px 6px;white-space:nowrap;border-top:1.5px solid %(blue)s;border-bottom:2px solid %(yellow)s;vertical-align:bottom;background:#e4edfd}
td{padding:4px 6px;border-bottom:1px solid #b5b5b5;font:9.5pt Arial,sans-serif;vertical-align:top}tr{break-inside:avoid}
td.n{font-weight:700}td.mu,.mu{color:#777}td.bad,.bad{color:#b3261e;font-weight:700}tr.med td{background:#fdf3cf;font-weight:700;border-top:1.5px solid %(yellow)s;border-bottom:1.5px solid %(yellow)s}
td.w{font-size:8.5pt}.nw{white-space:nowrap}th.grp{font-size:8.5pt;text-align:center}td.gap{width:18px}.sq.s{min-width:18px;height:18px;line-height:18px;font-size:8.5pt}td.c{font-family:Consolas,monospace;font-size:8.5pt}table.tight td{padding:2.5px 6px}table.tight td.c{font-size:7.6pt}table.log td{padding:2px 5px}table.log td.c{font-size:7.4pt;padding-right:0}p.m.s{font-size:8pt;line-height:1.2}
.sq{display:inline-block;min-width:22px;height:22px;line-height:22px;text-align:center;font:700 9.5pt Arial,sans-serif;margin:1px;padding:0 3px}
.sq.c3{border-radius:50%%}.mo{display:inline-block;font:700 8pt Arial,sans-serif;text-transform:uppercase;margin:0 3px 0 8px}
.cq{display:flex;gap:0;margin-top:6px;border:1.5px solid %(blue)s;border-top:4px solid %(yellow)s}.cq div{flex:1;padding:3px 10px 4px;border-right:1px solid %(blue)s}.cq div:last-child{border-right:0}.cq b{font:700 13pt Arial,sans-serif;display:block}.cq b.t{font-size:10pt;line-height:1.3;margin:2px 0 1px}.cq span{display:block;line-height:1.2;font:7.5pt Arial,sans-serif;text-transform:uppercase;color:#222}
ol.pts{margin:3px 0 0 44px;padding:0;list-style:lower-alpha}ol.pts li{margin-bottom:1px;padding-left:4px}table.sum td{white-space:nowrap}
.cap{font:700 8.5pt Arial,sans-serif;text-transform:uppercase;margin:4px 0 2px}.card{width:100%%;border:1px solid #000;margin-bottom:8px;display:block}
.rev{border:1.5px solid %(blue)s;border-top:4px solid %(yellow)s;padding:7px 14px 8px;margin:4px 0 0}.rev .ln{border-bottom:1px solid #777;height:22px}.rev b{font:700 9pt Arial,sans-serif;text-transform:uppercase}
.sig{display:flex;gap:24px;margin-top:26px;font:8.5pt Arial,sans-serif;text-transform:uppercase}.sig div{flex:1;border-top:1px solid #000;padding-top:3px}
.as{display:flex;gap:12px;align-items:stretch}.as .ov{width:170px;border:3px solid;display:flex;flex-direction:column;justify-content:center;text-align:center;padding:4px}.as .ov b{font:700 17pt Arial,sans-serif;letter-spacing:.5px;line-height:1.1}.as .ov span{font:7.5pt Arial,sans-serif;text-transform:uppercase;color:#222;margin-top:2px}.as table{flex:1}.bx{display:inline-block;width:11px;height:11px;border:1.2px solid #000;margin:0 3px 0 12px;vertical-align:-1px}.rev{font:9pt Arial,sans-serif}.ft{color:#333;font-size:8pt;font-style:italic;margin-top:6px}
.leg{font:8pt Arial,sans-serif;margin-top:4px}.leg .sq{min-width:13px;height:13px;line-height:13px;font-size:0;vertical-align:middle}
"""

MONTHS = "Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec"


def military(page):
    """Dates the military way ("17 DEC 2026 1042") and numbered paragraph headings; enclosure headings keep their own label."""
    page = re.sub(r"\b(\d{2}) (%s)\b((?: \d{4})?)(?: (\d{2}):(\d{2}))?" % MONTHS,
                  lambda m: "%s %s%s%s" % (m.group(1), m.group(2).upper(), m.group(3), (" %s%s" % (m.group(4), m.group(5))) if m.group(4) else ""), page)
    n = [0]

    def number(m):
        n[0] += 1
        return "<h2>%d.&nbsp; %s</h2>" % (n[0], m.group(1))
    return re.sub(r"<h2>(.*?)</h2>", number, page)


WEB_CSS = """
@media screen{html{background:#3a3d41}body{max-width:8.5in;margin:64px auto 30px;padding:.6in .65in;background:#fff;box-shadow:0 2px 14px rgba(0,0,0,.5)}
.bar{position:fixed;top:0;left:0;right:0;background:#161b22;border-bottom:1px solid #30363d;padding:9px 18px;display:flex;gap:14px;align-items:center;font:14px "Segoe UI",Arial,sans-serif;color:#8b949e;z-index:9}
.bar a{color:#58a6ff;text-decoration:none}.bar button{background:#1f6feb;color:#fff;border:0;border-radius:6px;padding:8px 16px;font:600 14px "Segoe UI",Arial,sans-serif;cursor:pointer}.bar .sp{flex:1}
.scr{text-align:center;font:700 9pt Arial,sans-serif;letter-spacing:.5px;margin-bottom:10px}.pb{margin-top:26px;padding-top:18px;border-top:1px dashed #999}}
@media print{.bar,.scr{display:none}}
"""


def build(want, days=30, sample=False, cards=6, web=None):
    """The report page (HTML) and the pilot's name. `web` (from site_build.py) makes the page the website serves
    (operator 2026-12-17: "it doesn't need to be a PDF, it can be a page with ability to generate a PDF"): it carries
    the data already loaded, where the card pictures are, and gets a "Save as PDF" bar; printing it gives the same
    report as the PDF."""
    cs, label, _ = find_pilot(want)
    name = label.split("|")[-1].strip()
    now = dt.datetime.now().astimezone()
    since = now - dt.timedelta(days=days)
    everyone = web["everyone"] if web else gp.load_passes(now.date())
    grp, _ = ps.grouped(everyone)
    plist = grp.get(cs, [])
    if not plist:
        raise SystemExit("%s has no passes" % label)
    recent = [p for p in plist if p["t"] >= since]
    logged = [p for p in plist if not p.get("manual")]
    first_log = min((p["t"] for p in logged), default=plist[0]["t"])

    # Marshal
    span = (now - first_log).days + 2
    events = web["events"] if web else mr.read_events(span)
    all_recs = web["recs"] if web else mr.link_passes(mr.approaches(events), everyone)
    recs = [r for r in all_recs if r["callsign"].lower() == cs]
    mrecent = [r for r in recs if r["checkin"] >= since]
    mcount = collections.Counter(m for t, _, m, o in events if (o.get("callsign") or "").lower() == cs and t >= since)
    landings, _, _ = radio_and_field(cs)
    health_to = last_health_day()

    # ---- page 1
    cfg = ps.cq_config()
    d, n = ps.cq_progress(plist, cfg)
    hrs_new, hrs_all = flight_time(name, since.date()), flight_time(name, dt.date(2000, 1, 1))
    legend = "".join('<span class="sq" style="background:%s"></span> %s &nbsp; ' % (gp.COLOURS[k][0], esc(gp.COLOURS[k][2]))
                     for k in ("_OK_", "OK", "(OK)", "---", "C", "B", "WO"))
    points = debrief_points(plist, recent, mrecent, mcount)
    n_traps = min(cards, sum(1 for p in logged if p.get("rig") and p["outcome"] == "trap"))
    encl = ["Pass cards, last %d traps" % n_traps] if n_traps else []
    if cards and recs:
        encl.append("Marshal cards, last %d approaches" % min(cards, sum(1 for r in recs if (r["case"] == "III" and r.get("radial") is not None) or (r["case"] in ("I", "II") and (r["fixes"] or r.get("pass"))))))
    memo = [("Date:", now.strftime("%d %b %Y")), ("Report:", "PPR-%s-%s" % (cs.split(" ")[-1], now.strftime("%y%m%d"))),
            ("From:", "Landing Signal Officer (Paddles), VMFA-225"), ("To:", esc(label.replace(" | ", ' "').upper() + '"')),
            ("Subj:", "PILOT PERFORMANCE REPORT FOR THE PERIOD %s TO %s" % (since.strftime("%d %b %Y"), now.strftime("%d %b %Y"))),
            ("Ref:", "(a) VMFA-225 Case I Recovery kneeboard card &nbsp; (b) VMFA-225 Case III Recovery kneeboard card")]
    if encl:
        memo.append(("Encl:", " &nbsp; ".join("(%d) %s" % (i + 1, e) for i, e in enumerate(encl))))
    parts = ["""<div class="lh"><img src="%s"><div class="c"><div class="u1">VMFA-225 &ldquo;VIKINGS&rdquo;</div><div class="u2">vSFG-7</div><div class="u3">CARRIER QUALIFICATION AND LANDING PERFORMANCE RECORD</div></div><div class="r">%s</div></div>
<table class="memo">%s</table><div class="rule"></div>""" % (
        web["patch"] if web else "file:///" + os.path.join(os.path.dirname(HERE), "vsfg7_patch.png").replace("\\", "/"), '<span class="stamp">SAMPLE</span>' if sample else "",
        "".join("<tr><td class='k'>%s</td><td>%s</td></tr>" % kv for kv in memo))]
    overall, lines = assess(plist)   # every pass on record (operator, 2026-12-17)
    parts.append("""<div class="sec"><h2>Assessment (all %d passes on record)</h2><div class="as"><div class="ov" style="%s"><b>%s</b><span>Overall</span></div>
<table><tr><th>Measure</th><th>Standard</th><th>Result</th><th>Rating</th></tr>%s</table></div>
<p class="m" style="margin:2px 0 0">Computed; the overall rating is the lowest line%s.</p></div>""" % (
        len(plist), box_style(overall, RATING), overall,
        "".join("<tr><td class='n'>%s</td><td>%s</td><td class='n'>%s</td><td class='n' style='color:%s'>%s</td></tr>" % (m, std, res, RATING[r], r) for m, std, res, r in lines),
        " (fewer than %d passes: not assessed)" % MIN_PASSES if overall == "NOT ASSESSED" else
        " (no pass in the past %d days: needs qual)" % QUAL_DAYS if overall == "NEEDS QUAL" else ""))
    parts.append("""<div class="sec"><h2>Summary</h2><table class="sum"><tr><th></th><th>Passes</th><th>Traps</th><th>Bolters</th><th>Wave-offs</th><th>Boarding rate</th><th>Grade average</th><th>3-wire</th><th>Flight time</th></tr>%s%s</table>
<div class="cq"><div><b>%d of %d</b><span>CQ day traps since %s</span></div><div><b>%d of %d</b><span>CQ night traps (Case III)</span></div><div><b>%s</b><span>Grade average, last 10 passes</span></div><div><b class="t">%s</b><span>Most common LSO remark (%s passes)</span></div></div></div>""" % (
        summary_row("Past %d days" % days, recent, hrs_new), summary_row("All passes", plist, hrs_all),
        min(d, cfg["day"]), cfg["day"], dt.date.fromisoformat(cfg["since"]).strftime("%d %b"), min(n, cfg["night"]), cfg["night"],
        "%.1f" % ps.stats(plist)["avg10"] if ps.stats(plist)["avg10"] is not None else "-", esc(re.sub(r" \(\d+\)$", "", ps.stats(plist)["fault"]).capitalize() or "-"), (re.findall(r"\((\d+)\)$", ps.stats(plist)["fault"]) or ["0"])[0]))
    parts.append("""<div class="sec"><h2>Pass record (oldest first)</h2><div>%s</div><div class="leg">%s a number is the wire; a circle is Case III. Chart: grade points per pass, line = average of the last five.</div>
<div style="margin-top:4px">%s</div></div>""" % (strip(plist), legend, trend(plist)))
    parts.append("""<div class="sec"><h2>Findings (past %d days)</h2>%s</div>""" % (
        days, ("<ol class='pts'>%s</ol>" % "".join("<li>%s</li>" % x for x in points)) if points else "<p class='m'>Not enough passes in this period.</p>"))

    # ---- glideslope / lineup
    seg_rows, n_new, n_all = seg_table([p for p in recent if not p.get("manual")], logged)
    if seg_rows:
        parts.append("""<div class="sec pb"><h2>Groove performance: glideslope and lineup</h2>
<table><tr><th></th><th colspan="3" class="grp">Past %d days (%d passes)</th><th></th><th colspan="3" class="grp">All tracked passes (%d)</th></tr>
<tr><th>Part of the groove</th><th>Glideslope</th><th>Lineup</th><th>AoA</th><th></th><th>Glideslope</th><th>Lineup</th><th>AoA</th></tr>%s</table>
<p class="m">Average error in each part of the groove, from Paddles' own tracking. Plus is high / right of centreline; "on" is within 0.15&deg; of the glideslope or 0.3&deg; of the centreline. On-speed AoA is %.1f.</p></div>""" % (
            days, n_new, n_all, seg_rows, ps.HORNET_ON_SPEED_AOA))

    # ---- Case I pattern
    pat = flown(logged)
    if pat:
        rows = []
        for p in pat[-18:]:
            rows.append("<tr><td class='nw'>%s</td><td class='nw'>%s %s</td>%s</tr>" % (
                p["t"].strftime("%d %b %H:%M"), pill(p, " s"), esc(RESULT[p["outcome"]]),
                "".join(pat_cell(pat_value(p, k, i), key, fmt) for k, i, key, fmt, _, _ in PAT_COLS)))
        med = []
        for k, i, key, fmt, _, _ in PAT_COLS:
            vals = [v for v in (pat_value(p, k, i) for p in pat) if v is not None]
            med.append(pat_cell(statistics.median(vals) if vals else None, key, fmt))
        parts.append("""<div class="sec"><h2>Case I pattern: flown against reference (a)</h2>
<table><tr><th>Pass</th><th>Result</th>%s</tr>%s<tr class="med"><td>Median</td><td>%d patterns</td>%s</tr></table>
<p class="m">Red is outside the kneeboard number by more than 100 ft (initial, break, abeam), 50 ft (the 90 and the 45), outside 1.0-1.5 nm abeam, or outside 15-18 s in the groove. A pass with no initial or break joined the pattern downwind (a bolter or wave-off going round again).%s</p></div>""" % (
            "".join("<th class='nw'>%s<br>%s</th>" % (a, b) for _, _, _, _, a, b in PAT_COLS), "".join(rows), len(pat), "".join(med),
            " The latest 18 patterns are listed; the median is over all %d." % len(pat) if len(pat) > 18 else ""))

    # ---- pass log
    rows = []
    for p in reversed(logged):
        g = (p.get("pattern") or {}).get("groove")
        rows.append("<tr><td class='nw'>%s</td><td>%s</td><td>%s</td><td class='nw'>%s %s</td><td class='n nw'>%s</td><td>%s</td><td class='nw'>%s</td><td class='c'>%s</td></tr>" % (
            p["t"].strftime("%d %b %H:%M"), esc(p.get("rig") or "-"), esc(p.get("case") or "-"), pill(p, " s"), esc(RESULT[p["outcome"]]), esc(grade_text(p)),
            p.get("wire") or "-", ("%.0f s" % g[0]) if g else "-", esc(p.get("comments") or "")))
    old = len(plist) - len(logged)
    parts.append("""<div class="pb"><h2>Pass log (newest first)</h2><table class="tight log"><tr><th>Date</th><th>Server</th><th>Case</th><th>Result</th><th>Grade</th><th>Wire</th><th>Groove</th><th>LSO remark</th></tr>%s</table>
<p class="m s"><b>Reading the remark:</b> LUL lined up left, LUR lined up right, LO low, H high, F fast, SLO slow; X at the start, IM in the middle, IC in close, AR at the ramp. (Brackets) mean a little; [BC] means no ball call was heard. Grade points: _OK_ 5, OK 4, (OK) 3, bolter 2.5, no grade (---) 2, wave-off 1, cut 0; a foul-deck wave-off is not scored. Boarding rate = traps / (traps + bolters); flight time is from the server's pilot statistics. Times are real time at the dev box.%s</p></div>""" % (
        "".join(rows), " %d earlier passes (%s to %s) were imported from the old squadron board with grade and wire only; they count in the totals and the board strip above." % (
            old, plist[0]["t"].strftime("%d %b"), max(p["t"] for p in plist if p.get("manual")).strftime("%d %b")) if old else ""))

    # ---- Marshal
    if recs:
        tick = lambda r: ", ".join(lab for k, lab in (("hold", "hold"), ("commence", "commence"), ("platform", "platform"), ("dirty", "dirty up"), ("handoff", "to Paddles")) if r[k]) or "-"
        rows = []
        for r in reversed(recs[-10:]):
            p = r["pass"]
            rows.append("<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>" % (
                r["checkin"].strftime("%d %b %H:%M"), esc(r["rig"]), esc(r["case"] or "-"), r["position"] or "-", ("angels %s" % r["angels"]) if r["angels"] else "-",
                esc(tick(r)), ("%s %s%s" % (pill(p, " s"), esc(grade_text(p)), " (%d min later)" % round((p["t"] - r["checkin"]).total_seconds() / 60)) if p else "<span class='mu'>no pass within 25 min</span>")))
        calls = [("Check-ins", len(mrecent)), ("Without marking mom's", mcount.get("Marshal: check-in without marking mom's", 0)),
                 ("Readbacks correct", mcount.get("Marshal: readback correct", 0)), ("Readbacks wrong", mcount.get("Marshal: readback wrong", 0))]
        parts.append("""<div class="sec pb"><h2>Marshal</h2><div class="cq">%s</div><p class="m">The boxes count the past %d days. Case I and II log only the check-in and the hand-off; Case III logs every step. The table lists the latest 10 of %d check-ins.</p>
<table class="tight"><tr><th>Checked in</th><th>Server</th><th>Case</th><th>Stack position</th><th>Assigned</th><th>Steps Marshal logged</th><th>Pass that followed</th></tr>%s</table></div>""" % (
            "".join("<div><b>%s</b><span>%s</span></div>" % (v, esc(k)) for k, v in calls), days, len(recs), "".join(rows)))

    # ---- field landings
    if landings:
        rows = []
        for f in reversed(landings[-15:]):
            code, _, rem = f["grade"].partition(":")
            side = (lambda m: "on centreline" if m == 0 else "%d m %s" % (abs(m), "right" if m > 0 else "left"))(int(f["td"][1])) if f["td"] else ""
            rows.append("<tr><td class='nw'>%s</td><td>%s</td><td>%s</td><td>%s</td><td class='nw'>%s</td><td class='n nw'>%s</td><td class='c'>%s</td><td class='nw'>%s</td></tr>" % (
                f["t"].strftime("%d %b %H:%M"), esc(f["rig"]), esc(f["field"]), esc(f["runway"]), esc(f["outcome"].capitalize()), esc(code.strip()), esc(rem.strip()),
                ("%s m, %s, %s fpm" % (f["td"][0], side, f["td"][2])) if f["td"] else "-"))
        parts.append("""<div class="sec"><h2>Field landings (graded approaches)</h2><table class="tight"><tr><th>Date</th><th>Server</th><th>Field</th><th>Rwy</th><th>Result</th><th>Grade</th><th style="width:44%%">Remark</th><th>Touchdown</th></tr>%s</table>
<p class="m">Graded by the tower the same way Paddles grades a pass (TD touchdown; LNG long, LRO long roll-out, SINK high sink rate, HARD hard landing). Touchdown is metres past the threshold, off the centreline, and the sink rate. %d graded approaches since %s.</p></div>""" % (
            "".join(rows), len(landings), landings[0]["t"].strftime("%d %b")))

    # (the Review paragraph - tick boxes, remark lines, signatures - was removed 2026-12-17, operator: blank lines are
    # no use on a page; typed review notes, if wanted, belong on the site)
    parts.append("""<div class="ft">Source: Paddles, Marshal and tower logs of the Day, Night and Foothold servers and the server's pilot statistics.%s Times are real time at the dev box.</div>""" % (
        " Field-landing data run through %s." % dt.date.fromisoformat(health_to).strftime("%d %b %Y") if landings and health_to else ""))

    # ---- the last traps' pass cards, newest first, two to a page
    traps = [p for p in logged if p.get("rig") and p["outcome"] == "trap"][-cards:] if cards else []
    if web:
        traps = [p for p in traps if web["pass"](p)]
    if traps:
        dayset = {p["t"].date().isoformat() for p in traps}
        imgs = ['<img class="card" src="%s">' % (web["pass"](p) if web else "data:image/png;base64," + base64.b64encode(card_png(p, label, dayset)).decode()) for p in reversed(traps)]
        for i in range(0, len(imgs), 2):
            parts.append("""<div class="pb">%s%s</div>""" % ("<h2 class='enc'>Enclosure (1): pass cards, last %d traps (newest first)</h2>" % len(traps) if i == 0 else "", "".join(imgs[i:i + 2])))
    # ---- the last Marshal cards (stack / pattern view with the flown track), newest first, two to a page
    c3 = [r for r in all_recs if r["case"] == "III" and r.get("radial") is not None]
    c1 = [r for r in all_recs if r["case"] in ("I", "II") and (r["fixes"] or r.get("pass"))]
    mine = sorted((r for r in c3 + c1 if r["callsign"].lower() == cs), key=lambda r: r["checkin"])[-cards:] if cards else []
    if web:
        mine = [r for r in mine if web["marshal"](r)]
    if mine:
        imgs = []
        for r in reversed(mine):
            src = web["marshal"](r) if web else "data:image/png;base64," + base64.b64encode(
                gp.screenshot(mc.build(r, c3 if r["case"] == "III" else c1, events, everyone), 1010, 1760, scale=1)).decode()
            imgs.append('<div class="cap">Checked in %s &middot; %s server</div><img class="card" src="%s">' % (
                r["checkin"].strftime("%d %b %Y %H:%M"), esc(r["rig"]), src))
        for i in range(0, len(imgs), 2):
            parts.append("""<div class="pb">%s%s</div>""" % ("<h2 class='enc'>Enclosure (%d): Marshal cards, last %d approaches (newest first)</h2>" % (2 if traps else 1, len(mine)) if i == 0 else "", "".join(imgs[i:i + 2])))
    page = "<!doctype html><html><head><meta charset='utf-8'><title>%s</title><style>%s%s</style></head><body>%s%s</body></html>" % (
        esc("Pilot Report - %s" % label), CSS % {"cls": CLASSIFICATION, "foot": "PPR - %s" % label.split("|")[0].strip().upper(), "blue": BLUE, "yellow": YELLOW}, WEB_CSS if web else "",
        "<div class='scr'>%s</div>" % CLASSIFICATION if web else "", "".join(parts))
    page = military(page)
    if web:   # after military(): the bar must keep its own wording
        page = page.replace("<body>", """<body><div class="bar"><a href="%s">&lsaquo; Back to %s</a><span class="sp"></span><span>Choose "Save as PDF" as the printer</span><button onclick="window.print()">Save as PDF / Print</button></div>""" % (web["back"], esc(name)), 1)
    return page, name


def main():
    args = [a for a in sys.argv[1:] if not a.startswith("--")]
    if not args:
        print(__doc__)
        return 2
    days = int(sys.argv[sys.argv.index("--days") + 1]) if "--days" in sys.argv else 30
    if "--days" in sys.argv:
        args = [a for a in args if a != str(days)]
    sample = "--sample" in sys.argv
    page, name = build(args[0], days, sample)
    today = dt.date.today()
    folder = os.path.join(gp.REPORTS, today.strftime("%Y-%m"))
    os.makedirs(folder, exist_ok=True)
    out = os.path.join(folder, "%s Pilot Report - %s%s.pdf" % (today.isoformat(), name, " SAMPLE" if sample else ""))
    to_pdf(page, out)
    print(out)
    return 0


if __name__ == "__main__":
    sys.exit(main())
