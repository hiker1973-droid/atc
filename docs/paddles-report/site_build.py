# -*- coding: utf-8 -*-
"""The pilot website, as static pages (operator 2026-12-17: "a website that will hold the pilot info ... show a pilot a
summary and the trap info"). This builds a LOCAL PREVIEW: nothing is uploaded or posted.

  index.html                 the squadron page: greenie board, links to the pilot pages that were built
  command.html               command only: pilot readiness and reports, Readback servers, switch ATC region
  squadron.html              squadron reports: trend, common faults, sessions, Marshal, leaderboards, participation, day against night
  pilots/<callsign>.html     one pilot: overview (assessment, numbers, CQ, findings), traps (every pass, click one for
                             its pass card and Marshal card), pattern, Marshal, field landings, the PDF report
  pilots/<callsign>/*.png    the cards (kept between builds; --force draws them again)

Same data as pilot_report.py (it reuses its functions), read from the dev box only.

Run:  python -I -B docs/paddles-report/site_build.py Jedi [more pilots] [--days 30] [--force] [--out <folder>]
"""
import collections
import datetime as dt
import html
import os
import re
import shutil
import statistics
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import greenie_post as gp  # noqa: E402
import marshal_card as mc  # noqa: E402
import marshal_report as mr  # noqa: E402
import pass_cards as pc  # noqa: E402
import pilot_report as pr  # noqa: E402
import pilot_stats as ps  # noqa: E402
import training_recs as tr  # noqa: E402

OUT = os.path.join(os.path.dirname(gp.REPORTS), "Pilot Site Preview")
esc = pr.esc
# Parts only LSOs and command see once the site is online: pilot-site/functions/_middleware.js removes every element
# carrying data-lso for anyone else (the local preview shows everything).
LSO = " data-lso"
LSO_TABS = {"readiness", "report", "summary"}
RATING = {"PASS": "#3fb950", "NEEDS WORK": "#f0883e", "FAIL": "#f85149", "NEEDS QUAL": "#ffd633", "NOT ASSESSED": "#8b949e"}


def rating_cell(overall):
    """Readiness-table rating: NEEDS QUAL is a yellow box (operator 2026-12-18), the rest coloured text."""
    if overall == "NEEDS QUAL":
        return "<td class='n'><span style='background:#ffd633;color:#1a1a1a;padding:2px 7px;border-radius:4px;white-space:nowrap'>NEEDS QUAL</span></td>"
    return "<td class='n' style='color:%s'>%s</td>" % (RATING[overall], overall)

CSS = tr.CSS + """
:root{--bg:#0d1117;--panel:#161b22;--line:#30363d;--soft:#21262d;--ink:#e6edf3;--mut:#8b949e;--acc:#58a6ff}
*{box-sizing:border-box}html{scroll-behavior:smooth}
body{margin:0;background:var(--bg);color:#c9d1d9;font:15px/1.45 "Segoe UI",Arial,Helvetica,sans-serif}
a{color:var(--acc);text-decoration:none}a:hover{text-decoration:underline}
header{display:flex;align-items:center;gap:14px;padding:12px 20px;background:var(--panel);border-bottom:1px solid var(--line)}
header img{height:52px}header .t{font-size:20px;font-weight:700;color:var(--ink)}header .s{color:var(--mut);font-size:13px}
header .r{margin-left:auto;text-align:right;color:var(--mut);font-size:14px;font-weight:600}
.pv{background:#3d2e00;color:#f2cc60;font-size:13px;padding:6px 20px;border-bottom:1px solid #5c4500}
main{max-width:1180px;margin:0 auto;padding:16px 20px 60px}
nav.tabs{display:flex;gap:4px;flex-wrap:wrap;border-bottom:1px solid var(--line);margin:14px 0 16px}
nav.tabs a{padding:8px 14px;color:var(--mut);border:1px solid transparent;border-bottom:0;border-radius:6px 6px 0 0;font-weight:600}
nav.tabs a.on{color:var(--ink);background:var(--panel);border-color:var(--line)}nav.tabs a:hover{text-decoration:none;color:var(--ink)}
section{display:none}section.on{display:block}
h1{font-size:26px;color:var(--ink);margin:6px 0 2px}h2{font-size:16px;color:var(--ink);margin:22px 0 8px;padding-bottom:5px;border-bottom:1px solid var(--line)}
.sub{color:var(--mut);font-size:13px}.m{color:var(--mut);font-size:13px;margin:6px 0}
.panel{background:var(--panel);border:1px solid var(--line);border-radius:8px;padding:14px 16px}
.as{display:flex;gap:16px;flex-wrap:wrap;align-items:stretch}.ov{min-width:210px;border:3px solid;border-radius:8px;display:flex;flex-direction:column;justify-content:center;text-align:center;padding:12px}
.ov b{font-size:26px;letter-spacing:.5px;line-height:1.1}.ov span{font-size:11px;text-transform:uppercase;color:var(--mut);margin-top:4px}.as .tw{flex:1;min-width:300px}
.tiles{display:grid;grid-template-columns:repeat(auto-fit,minmax(130px,1fr));gap:10px;margin-top:12px}
.tile{background:var(--panel);border:1px solid var(--line);border-radius:8px;padding:10px 12px}.tile b{display:block;font-size:24px;color:var(--ink)}.tile span{font-size:12px;color:var(--mut)}.tile i{display:block;font-style:normal;font-size:11px;color:#6e7681;margin-top:2px}
.bar{height:10px;background:var(--soft);border-radius:5px;overflow:hidden;margin-top:6px}.bar div{height:100%;background:#3fb950}
.tw{overflow-x:auto}table{border-collapse:collapse;width:100%}th{font-size:12px;color:var(--mut);text-align:left;padding:6px 8px;border-bottom:1px solid var(--line);white-space:nowrap;vertical-align:bottom}
td{padding:6px 8px;border-bottom:1px solid var(--soft);vertical-align:top}td.n{font-weight:700;color:var(--ink)}td.mu,.mu{color:#6e7681}td.bad,.bad{color:#f85149;font-weight:700}
tr.med td{background:#1c2330;font-weight:700;color:var(--ink)}td.c{font-family:Consolas,monospace;font-size:12.5px}.nw{white-space:nowrap}th.grp{text-align:center;color:var(--ink)}td.gap{width:18px}
.sq{display:inline-block;min-width:26px;height:26px;line-height:26px;text-align:center;font-weight:700;font-size:13px;border-radius:3px;margin:1px;padding:0 4px}.sq.c3{border-radius:50%}.sq.s{min-width:22px;height:22px;line-height:22px;font-size:12px}
.solobar{display:none;margin:0 0 10px}#traps.solo .solobar{display:block}#traps.solo .chips,#traps.solo .listnote,#traps.solo tr[data-k]:not(.keep),#traps.solo tr.det:not(.keep){display:none}
.rigs{display:grid;grid-template-columns:repeat(auto-fit,minmax(340px,1fr));gap:14px;margin-top:14px}.rh{display:flex;justify-content:space-between;align-items:center;gap:10px;font-weight:700}.rh b{color:var(--ink);font-size:17px}
.sts{display:flex;flex-wrap:wrap;gap:4px 14px;margin:8px 0;font-size:13px}.st i{display:inline-block;width:9px;height:9px;border-radius:50%;margin-right:5px}
table.kv{table-layout:fixed}table.kv td{padding:3px 8px 3px 0;border:0;font-size:13.5px;overflow-wrap:anywhere}table.kv td:first-child{color:var(--mut);white-space:nowrap;width:120px}
.rg{margin-top:6px;font-size:13px}.chip{display:inline-block;background:var(--soft);border-radius:10px;padding:1px 8px;margin:2px 2px 0 0;font-size:12px}
.al{font-size:12.5px;padding:3px 8px;border-left:3px solid #e8b400;background:#2a2410;margin-top:3px}.al.error{border-color:#f85149;background:#2d1215}
a.pl,a.pl:hover{text-decoration:none}a.pl:hover .sq{box-shadow:0 0 0 2px #fff}
.sq[style*="#000000"]{outline:1px solid #484f58;outline-offset:-1px}.mo{display:inline-block;font-size:11px;color:var(--mut);margin:0 4px 0 10px;text-transform:uppercase}
.leg{font-size:12px;color:var(--mut);margin-top:6px}.leg .sq{min-width:13px;height:13px;line-height:13px;font-size:0;vertical-align:middle}
ul.pts{margin:6px 0 0 20px;padding:0}ul.pts li{margin-bottom:4px}ul.pts b{color:var(--ink)}
.chips{display:flex;gap:6px;flex-wrap:wrap;margin-bottom:10px}.chips button{background:var(--panel);color:#c9d1d9;border:1px solid var(--line);border-radius:14px;padding:4px 12px;font:inherit;font-size:13px;cursor:pointer}.chips button.on{background:#1f6feb;border-color:#1f6feb;color:#fff}
tr.row{cursor:pointer}tr.row:hover td{background:#1c2330}tr.plain td:first-child{padding-left:22px}tr.row td:first-child::before{content:"\\25B8";color:var(--mut);margin-right:6px}tr.row.open td:first-child::before{content:"\\25BE"}
tr.det{display:none}tr.det.open{display:table-row}tr.det td{background:#0b0f14;padding:10px 8px 16px}
.card{display:block;width:100%;max-width:1100px;border:1px solid var(--line);border-radius:6px;margin-top:8px}.words{color:#c9d1d9;font-size:13.5px;margin-bottom:4px}.cap{font-size:12px;color:var(--mut);text-transform:uppercase;margin-top:12px}
.btn{display:inline-block;background:#1f6feb;color:#fff;border-radius:6px;padding:8px 16px;font-weight:600}.btn:hover{text-decoration:none;background:#388bfd}
table.board td{border-bottom:1px solid var(--soft);padding:3px 4px}table.board td.n{padding-right:14px;white-space:nowrap}table.board td.a{color:var(--mut);padding-right:10px}
footer{color:#6e7681;font-size:12px;margin-top:30px;border-top:1px solid var(--line);padding-top:10px}
@media print{header .r,.pv,nav.tabs,.btn,footer{display:none!important}body{background:#fff;color:#000}.panel,.tile{background:#fff}h1,h2,td.n,.tile b{color:#000}}
@media(max-width:700px){main{padding:10px}header{flex-wrap:wrap}h1{font-size:21px}.ov{min-width:100%}}
"""

JS = """
function tab(){var h=location.hash.slice(1).split('/')[0];var s=(h&&document.getElementById(h))||document.querySelector('section');
document.querySelectorAll('section').forEach(function(x){x.classList.toggle('on',x===s)});
document.querySelectorAll('nav.tabs a').forEach(function(a){a.classList.toggle('on',a.getAttribute('href')==='#'+s.id)});}
window.addEventListener('hashchange',tab);tab();
document.querySelectorAll('tr.row').forEach(function(r){r.addEventListener('click',function(){var d=r.nextElementSibling;r.classList.toggle('open');d.classList.toggle('open');
d.querySelectorAll('img[data-src]').forEach(function(i){i.src=i.dataset.src;i.removeAttribute('data-src')});});});
document.querySelectorAll('.chips button').forEach(function(b){b.addEventListener('click',function(){var k=b.dataset.k;
b.parentNode.querySelectorAll('button').forEach(function(x){x.classList.toggle('on',x===b)});
document.querySelectorAll('#traps tr[data-k]').forEach(function(r){var show=k==='all'||r.dataset.k===k;r.style.display=show?'':'none';if(!show&&r.classList.contains('row')){r.classList.remove('open');r.nextElementSibling.classList.remove('open')}});});});
function deep(){var t=document.getElementById('traps');if(!t)return;t.classList.remove('solo');t.querySelectorAll('tr.keep').forEach(function(x){x.classList.remove('keep')});
if(location.hash.indexOf('/')>0){var r=document.getElementById(location.hash.slice(1).split('/')[1]);if(r){if(r.style.display==='none'){var a=document.querySelector('.chips button[data-k=all]');if(a)a.click()}if(!r.classList.contains('open'))r.click();
r.classList.add('keep');r.nextElementSibling.classList.add('keep');t.classList.add('solo');window.scrollTo(0,0)}}}
window.addEventListener('hashchange',deep);deep();
"""


def slug(cs):
    return re.sub(r"[^a-z0-9]+", "-", cs.lower()).strip("-")


def when(t):
    return t.strftime("%d %b %Y %H:%M")


def plink(p, cs, root, size=""):
    """A board square that opens the pass's card (operator 2026-12-17: "click on their trap in greenie board and pull
    up the trap profile"). Passes typed in from the old board have no track, so no card: a plain square."""
    sq = pr.pill(p, size)
    if p.get("manual"):
        return sq
    return "<a class='pl' href='%spilots/%s.html#traps/p%s' title='%s  %s  (open the pass card)'>%s</a>" % (
        root, slug(cs), p["t"].strftime("%Y%m%d%H%M%S"), when(p["t"]), esc(pr.grade_text(p)), sq)


def strip(plist, cs, root):
    """The pilot's board: every pass, oldest on the left, a month label where the month changes; squares open the card."""
    out, month = [], None
    for p in plist:
        m = p["t"].strftime("%b")
        if m != month:
            out.append('<span class="mo">%s</span>' % m)
            month = m
        out.append(plink(p, cs, root))
    return "".join(out)


def trend(plist):
    scored = [(p, gp.points(p)) for p in plist if gp.points(p) is not None]
    if len(scored) < 3:
        return ""
    W, H, L, R, T, B = 900, 150, 26, 8, 8, 20
    x = lambda i: L + (W - L - R) * i / max(1, len(scored) - 1)
    y = lambda v: T + (H - T - B) * (1 - v / 5.0)
    s = ['<svg viewBox="0 0 %d %d" width="100%%" xmlns="http://www.w3.org/2000/svg" font-family="Arial">' % (W, H)]
    for v in range(6):
        s.append('<line x1="%d" y1="%.1f" x2="%d" y2="%.1f" stroke="#21262d"/><text x="%d" y="%.1f" font-size="10" fill="#6e7681" text-anchor="end">%d</text>' % (
            L, y(v), W - R, y(v), L - 6, y(v) + 3, v))
    roll = []
    for i in range(len(scored)):
        win = [v for _, v in scored[max(0, i - 4):i + 1]]
        roll.append("%.1f,%.1f" % (x(i), y(sum(win) / len(win))))
    s.append('<polyline points="%s" fill="none" stroke="#58a6ff" stroke-width="2"/>' % " ".join(roll))
    month = None
    for i, (p, v) in enumerate(scored):
        col = gp.COLOURS[gp.board_key(p)][0]
        s.append('<circle cx="%.1f" cy="%.1f" r="4" fill="%s" stroke="%s" stroke-width="1"><title>%s  %s</title></circle>' % (
            x(i), y(v), col, "#8b949e" if col == "#000000" else "#0d1117", when(p["t"]), esc(pr.grade_text(p))))
        m = p["t"].strftime("%b")
        if m != month:
            s.append('<text x="%.1f" y="%d" font-size="10" fill="#8b949e">%s</text>' % (x(i) - 3, H - 5, m))
            month = m
    return "".join(s) + "</svg>"


def shell(title, sub, body, root, right="", script=True):
    return """<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title><style>%s</style></head>
<body><header><a href="%sindex.html"><img src="%spatch.png" alt=""></a><div><div class="t">VMFA-225 Vikings &middot; Pilot Records</div><div class="s">%s</div></div><div class="r"><a href="%sindex.html">Greenie board</a> &nbsp;&middot;&nbsp; <a href="%ssquadron.html">Squadron reports</a><span data-lso> &nbsp;&middot;&nbsp; <a href="%scommand.html">Command</a></span>%s</div></header>
<div class="pv">Local preview on the dev box. Nothing here is online.</div>
<main>%s<footer>Built %s from the Paddles, Marshal and tower logs of the Day, Night and Foothold servers. Times are real time at the dev box.</footer></main>%s</body></html>""" % (
        esc(title), CSS, root, root, sub, root, root, root, right, body, dt.datetime.now().strftime("%d %b %Y %H:%M"), "<script>%s</script>" % JS if script else "")


def cached(path, make, force):
    if force or not os.path.exists(path):
        open(path, "wb").write(make())
    return os.path.basename(path)


def build_pilot(want, ctx, days, force, out):
    cs, label, _ = pr.find_pilot(want)
    name = label.split("|")[-1].strip()
    now, everyone, events, all_recs = ctx["now"], ctx["everyone"], ctx["events"], ctx["recs"]
    since = now - dt.timedelta(days=days)
    plist = ctx["grp"].get(cs, [])
    if not plist:
        print("%s: no passes, skipped" % label)
        return None
    recent = [p for p in plist if p["t"] >= since]
    logged = [p for p in plist if not p.get("manual")]
    recs = [r for r in all_recs if r["callsign"].lower() == cs]
    mrecent = [r for r in recs if r["checkin"] >= since]
    mcount = collections.Counter(m for t, _, m, o in events if (o.get("callsign") or "").lower() == cs and t >= since)
    landings, _, _ = pr.radio_and_field(cs)
    folder = os.path.join(out, "pilots", slug(cs))
    os.makedirs(folder, exist_ok=True)
    img = slug(cs) + "/"

    # ---- cards: one per logged pass, one per Marshal approach that can be drawn
    c3 = [r for r in all_recs if r["case"] == "III" and r.get("radial") is not None]
    c1 = [r for r in all_recs if r["case"] in ("I", "II") and (r["fixes"] or r.get("pass"))]
    mfile = {}
    for r in recs:
        group = c3 if r in c3 else c1 if r in c1 else None
        if group is None:
            continue
        f = os.path.join(folder, "marshal-%s.png" % r["checkin"].strftime("%Y%m%d-%H%M%S"))
        mfile[id(r)] = cached(f, lambda r=r, group=group: gp.screenshot(mc.build(r, group, events, everyone), 1010, 1760, scale=1), force)
    by_pass = {id(r["pass"]): r for r in recs if r.get("pass")}
    pfile = {}
    for p in logged:
        if p.get("rig"):
            f = os.path.join(folder, "pass-%s.png" % p["t"].strftime("%Y%m%d-%H%M%S"))
            pfile[id(p)] = cached(f, lambda p=p: pr.card_png(p, label, {p["t"].date().isoformat()}), force)
    print("%s: %d pass cards, %d Marshal cards" % (label, len(pfile), len(mfile)))

    # ---- overview
    overall, lines = pr.assess(plist)   # every pass on record (operator, 2026-12-17)
    st_new, st_all = ps.stats(recent), ps.stats(plist)
    hrs_new, hrs_all = pr.flight_time(name, since.date()), pr.flight_time(name, dt.date(2000, 1, 1))
    f = lambda v, fmt: "-" if v is None else fmt % v
    tiles = [("Passes", st_new["n"], st_all["n"]), ("Traps", st_new["traps"], st_all["traps"]), ("Bolters", st_new["bolters"], st_all["bolters"]),
             ("Wave-offs", st_new["wos"], st_all["wos"]), ("Boarding rate", f(st_new["boarding"], "%.0f%%"), f(st_all["boarding"], "%.0f%%")),
             ("Grade average", f(st_new["avg"], "%.1f"), f(st_all["avg"], "%.1f")), ("3-wire", f(st_new["three"], "%.0f%%"), f(st_all["three"], "%.0f%%")),
             ("Flight hours", "%.1f" % hrs_new[0] if hrs_new[2] else "-", "%.1f" % hrs_all[0] if hrs_all[2] else "-")]
    cfg = ps.cq_config()
    d, n = ps.cq_progress(plist, cfg)
    cq = "".join('<div class="tile"><b>%d of %d</b><span>%s</span><div class="bar"><div style="width:%d%%"></div></div></div>' % (
        min(v, need), need, lab, round(100.0 * min(v, need) / need) if need else 0)
        for lab, v, need in (("CQ day traps since %s" % dt.date.fromisoformat(cfg["since"]).strftime("%d %b"), d, cfg["day"]), ("CQ night traps (Case III)", n, cfg["night"])))
    legend = "".join('<span class="sq" style="background:%s"></span> %s &nbsp; ' % (gp.COLOURS[k][0], esc(gp.COLOURS[k][2])) for k in ("_OK_", "OK", "(OK)", "---", "C", "B", "WO"))
    points = pr.debrief_points(plist, recent, mrecent, mcount)
    last_trap = next((p for p in reversed(logged) if p["outcome"] == "trap" and id(p) in pfile), None)
    overview = """<div class="tiles" style="margin-top:0">%s</div><p class="m">Large number: past %d days. Small number: all passes on record.</p><div class="tiles">%s</div>
<h2>Every pass, oldest first</h2><p class="m">Click a square for that pass's card.</p><div>%s</div><div class="leg">%s a number is the wire; a circle is Case III</div><div style="margin-top:10px">%s</div>
<p class="m">Dots are the grade points of each pass (hover for the date); the line is the average of the last five passes.</p>
<h2>What the numbers show (past %d days)</h2>%s%s""" % (
        "".join('<div class="tile"><b>%s</b><span>%s</span><i>all: %s</i></div>' % (a, lab, b) for lab, a, b in tiles), days, cq,
        strip(plist, cs, "../"), legend, trend(plist), days,
        ("<ul class='pts'>%s</ul>" % "".join("<li>%s</li>" % x for x in points)) if points else "<p class='m'>Not enough passes in this period.</p>",
        ('<h2>Latest trap</h2><div class="sub">%s &middot; <a href="#traps">all passes</a></div><img class="card" src="%s%s" alt="Pass card">' % (
            when(last_trap["t"]), img, pfile[id(last_trap)])) if last_trap else "")

    # ---- traps
    days_flown = {p["t"].date().isoformat() for p in logged}
    tracks = pc.read_logged(days_flown, "Paddles: pass pattern", "pattern")
    fire = lambda p: " <span title='Shit hot break'>&#128293;</span>" if p.get("rig") and pc.hot_break(p, pc.match(p, tracks)) is not None else ""   # the pass card's rule
    rows = []
    for p in reversed(plist):
        g = (p.get("pattern") or {}).get("groove")
        kind = {"trap": "trap", "bolter": "bolter", "wave off": "wo"}[p["outcome"]]
        cells = "<td class='nw'>%s</td><td>%s</td><td>%s</td><td class='nw'>%s %s%s</td><td class='n nw'>%s</td><td>%s</td><td class='nw'>%s</td><td class='c'>%s</td>" % (
            p["t"].strftime("%d %b %Y") if p.get("manual") else when(p["t"]), esc(p.get("rig") or "-"), esc(p.get("case") or ("III" if p.get("case3") else "-")),
            pr.pill(p, " s"), esc(pr.RESULT[p["outcome"]]), fire(p), esc(pr.grade_text(p)), p.get("wire") or "-", ("%.0f s" % g[0]) if g else "-",
            "<span class='mu'>imported from the old board</span>" if p.get("manual") else esc(p.get("comments") or ""))
        if id(p) not in pfile:
            rows.append("<tr data-k='%s' class='plain'>%s</tr>" % (kind, cells))
            continue
        r = by_pass.get(id(p))
        det = ["<div class='words'>%s</div>" % esc((pc.remark(p.get("comments")) or "").capitalize() or "No remark.")]
        faults = (p.get("pattern_faults") or []) if pr.flown([p]) else []   # a Case III straight-in has no pattern to fault
        if faults:
            det.append("<div class='sub'>Pattern: %s</div>" % esc("; ".join(faults)))
        det.append('<div class="cap">Pass card</div><img class="card" data-src="%s%s" alt="Pass card">' % (img, pfile[id(p)]))
        if r is not None and id(r) in mfile:
            det.append('<div class="cap">Marshal card &middot; checked in %s</div><img class="card" data-src="%s%s" alt="Marshal card">' % (when(r["checkin"]), img, mfile[id(r)]))
        rows.append("<tr class='row' data-k='%s' id='p%s'>%s</tr><tr class='det'><td colspan='8'>%s</td></tr>" % (kind, p["t"].strftime("%Y%m%d%H%M%S"), cells, "".join(det)))
    traps = """<p class="solobar"><a class="btn" href="#traps">Show all passes</a></p><div class="chips"><button data-k="all" class="on">All %d</button><button data-k="trap">Traps %d</button><button data-k="bolter">Bolters %d</button><button data-k="wo">Wave-offs %d</button></div>
<div class="tw"><table><tr><th>Date</th><th>Server</th><th>Case</th><th>Result</th><th>Grade</th><th>Wire</th><th>Groove</th><th>LSO remark</th></tr>%s</table></div>
<p class="m"><span class="listnote">Click a pass for its card. </span><b>Reading the remark:</b> LUL lined up left, LUR lined up right, LO low, H high, F fast, SLO slow; X at the start, IM in the middle, IC in close, AR at the ramp. (Brackets) mean a little; [BC] means no ball call was heard. &#128293; is a shit hot break: the break started at or behind the ship, and he trapped.</p>""" % (
        len(plist), sum(1 for p in plist if p["outcome"] == "trap"), sum(1 for p in plist if p["outcome"] == "bolter"), sum(1 for p in plist if p["outcome"] == "wave off"), "".join(rows))

    # ---- pattern
    seg_rows, n_new, n_all = pr.seg_table([p for p in recent if not p.get("manual")], logged)
    pat = pr.flown(logged)
    prow = []
    for p in reversed(pat):
        prow.append("<tr><td class='nw'><a href='#traps/p%s'>%s</a></td><td class='nw'>%s %s</td>%s</tr>" % (
            p["t"].strftime("%Y%m%d%H%M%S"), when(p["t"]), pr.pill(p, " s"), esc(pr.RESULT[p["outcome"]]),
            "".join(pr.pat_cell(pr.pat_value(p, k, i), key, fmt) for k, i, key, fmt, _, _ in pr.PAT_COLS)))
    med = []
    for k, i, key, fmt, _, _ in pr.PAT_COLS:
        vals = [v for v in (pr.pat_value(p, k, i) for p in pat) if v is not None]
        med.append(pr.pat_cell(statistics.median(vals) if vals else None, key, fmt))
    pattern = """<h2 style="margin-top:0">In the groove: glideslope and lineup</h2><div class="tw"><table><tr><th></th><th colspan="3" class="grp">Past %d days (%d passes)</th><th></th><th colspan="3" class="grp">All tracked passes (%d)</th></tr>
<tr><th>Part of the groove</th><th>Glideslope</th><th>Lineup</th><th>AoA</th><th></th><th>Glideslope</th><th>Lineup</th><th>AoA</th></tr>%s</table></div>
<p class="m">Average error in each part of the groove. Plus is high / right of centreline; "on" is within 0.15&deg; of the glideslope or 0.3&deg; of the centreline. On-speed AoA is %.1f.</p>
<h2>Case I pattern against the kneeboard</h2><div class="tw"><table><tr><th>Pass</th><th>Result</th>%s</tr><tr class="med"><td>Median</td><td>%d patterns</td>%s</tr>%s</table></div>
<p class="m">Red is outside the kneeboard number by more than 100 ft (initial, break, abeam), 50 ft (the 90 and the 45), outside 1.0-1.5 nm abeam, or outside 15-18 s in the groove. A pass with no initial or break joined the pattern downwind (a bolter or wave-off going round again).</p>""" % (
        days, n_new, n_all, seg_rows or "<tr><td colspan='8' class='mu'>No tracked passes.</td></tr>", ps.HORNET_ON_SPEED_AOA,
        "".join("<th>%s<br>%s</th>" % (a, b) for _, _, _, _, a, b in pr.PAT_COLS), len(pat), "".join(med), "".join(prow))

    # ---- Marshal
    tick = lambda r: ", ".join(lab for k, lab in (("hold", "hold"), ("commence", "commence"), ("platform", "platform"), ("dirty", "dirty up"), ("handoff", "to Paddles")) if r[k]) or "-"
    mrow = []
    for r in reversed(recs):
        p = r["pass"]
        cells = "<td class='nw'>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td>" % (
            when(r["checkin"]), esc(r["rig"]), esc(r["case"] or "-"), r["position"] or "-", ("angels %s" % r["angels"]) if r["angels"] else "-", esc(tick(r)),
            ("%s %s (%d min later)" % (pr.pill(p, " s"), esc(pr.grade_text(p)), round((p["t"] - r["checkin"]).total_seconds() / 60))) if p else "<span class='mu'>no pass within 25 min</span>")
        if id(r) in mfile:
            mrow.append("<tr class='row'>%s</tr><tr class='det'><td colspan='7'><img class='card' data-src='%s%s' alt='Marshal card'></td></tr>" % (cells, img, mfile[id(r)]))
        else:
            mrow.append("<tr class='plain'>%s</tr>" % cells)
    boxes = [("Check-ins, past %d days" % days, len(mrecent)), ("Readbacks correct", mcount.get("Marshal: readback correct", 0)), ("Readbacks wrong", mcount.get("Marshal: readback wrong", 0))]
    marshal = """<div class="tiles" style="margin-top:0">%s</div><p class="m">Click a check-in for its Marshal card. Case I and II log only the check-in and the hand-off; Case III logs every step.</p>
<div class="tw"><table><tr><th>Checked in</th><th>Server</th><th>Case</th><th>Stack position</th><th>Assigned</th><th>Steps Marshal logged</th><th>Pass that followed</th></tr>%s</table></div>""" % (
        "".join('<div class="tile"><b>%s</b><span>%s</span></div>' % (v, esc(k)) for k, v in boxes), "".join(mrow) or "<tr><td colspan='7' class='mu'>No check-ins on record.</td></tr>")

    # ---- field landings
    frow = []
    for x in reversed(landings):
        code, _, rem = x["grade"].partition(":")
        side = (lambda m: "on centreline" if m == 0 else "%d m %s" % (abs(m), "right" if m > 0 else "left"))(int(x["td"][1])) if x["td"] else ""
        frow.append("<tr><td class='nw'>%s</td><td>%s</td><td>%s</td><td>%s</td><td class='nw'>%s</td><td class='n nw'>%s</td><td class='c'>%s</td><td class='nw'>%s</td></tr>" % (
            when(x["t"]), esc(x["rig"]), esc(x["field"]), esc(x["runway"]), esc(x["outcome"].capitalize()), esc(code.strip()), esc(rem.strip()),
            ("%s m, %s, %s fpm" % (x["td"][0], side, x["td"][2])) if x["td"] else "-"))
    field = """<div class="tw"><table><tr><th>Date</th><th>Server</th><th>Field</th><th>Rwy</th><th>Result</th><th>Grade</th><th>Remark</th><th>Touchdown</th></tr>%s</table></div>
<p class="m">Graded by the tower the same way Paddles grades a pass (TD touchdown; LNG long, LRO long roll-out, SINK high sink rate, HARD hard landing). Touchdown is metres past the threshold, off the centreline, and the sink rate. Field data run through %s.</p>""" % (
        "".join(frow) or "<tr><td colspan='8' class='mu'>No graded field landings on record.</td></tr>", pr.last_health_day() or "-")

    # ---- the full report as a page (pilot_report.py's military format); its bar prints it / saves it as a PDF.
    # Command only: the sign-in service refuses .../report to anyone else.
    page, _ = pr.build(cs, days, False, 6, web={"everyone": everyone, "events": events, "recs": all_recs, "patch": "../../patch.png",
                                                 "pass": lambda p: pfile.get(id(p)), "marshal": lambda r: mfile.get(id(r)), "back": "../%s.html" % slug(cs)})
    open(os.path.join(folder, "report.html"), "w", encoding="utf-8").write(page)
    if os.path.exists(os.path.join(folder, "report.pdf")):
        os.remove(os.path.join(folder, "report.pdf"))
    report = """<p>The full report in squadron format, with the last six trap cards and Marshal cards, for review with the pilot.</p>
<p><a class="btn" href="%sreport.html">Open the full report</a></p><p class="m">It opens as a page; its "Save as PDF / Print" button makes the PDF. Built fresh with the site.</p>""" % img

    # ---- the summary report, command only (operator 2026-12-17: "when you click on a pilot I want to be able to see a
    # summary report (only for command)"). First tab, so it is what command lands on; the sign-in service removes it for pilots.
    ago = (now.date() - plist[-1]["t"].date()).days
    currency, ccol = ("Current", "#3fb950") if ago <= 14 else ("Quiet", "#e8b400") if ago <= 30 else ("Lapsed", "#f85149")
    srow = lambda lab, st, hrs: "<tr><td class='n'>%s</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>" % (
        lab, st["n"], st["traps"], st["bolters"], st["wos"], f(st["boarding"], "%.0f%%"), f(st["avg"], "%.1f"), f(st["three"], "%.0f%%"), ("%.1f h" % hrs[0]) if hrs[2] else "-")
    dayp, nightp = [p for p in plist if not ps.is_night(p)], [p for p in plist if ps.is_night(p)]
    remarks = pr.lso_faults([p for p in logged if (p.get("comments") or "").strip()])
    graded_n = sum(1 for p in logged if (p.get("comments") or "").strip())
    pts_ok = [gp.points(r["pass"]) for r in recs if r["pass"] and gp.points(r["pass"]) is not None]
    facts = [("Last pass", "%s (%d days ago)" % (plist[-1]["t"].strftime("%d %b %Y"), ago)), ("Currency", "<b style='color:%s'>%s</b>" % (ccol, currency)),
             ("CQ day traps", "%d of %d" % (min(d, cfg["day"]), cfg["day"])), ("CQ night traps", "%d of %d" % (min(n, cfg["night"]), cfg["night"])),
             ("Passes, past %d days" % days, str(st_new["n"])), ("Nights at the boat", str(len({session_day(p["t"]) for p in plist}))),
             ("Marshal check-ins", "%d (%d in the past %d days)" % (len(recs), len(mrecent), days)),
             ("Passes after a check-in", ("%d, grade average %.1f" % (len(pts_ok), statistics.mean(pts_ok))) if pts_ok else "none"),
             ("Graded field landings", str(len(landings)))]
    summary = """<div class="as"><div class="ov" style="%s"><b>%s</b><span%s>Computed rating</span></div>
<div class="tw panel"><table><tr><th>Measure</th><th>Standard</th><th>Result</th><th>Rating</th></tr>%s</table></div></div>
<p class="m">Command only: pilots do not see this tab. The rating is the lowest of the three lines: the grade average of the last 10 passes, the boarding rate over the last %d attempts (traps and bolters), and cut passes over every pass on record.</p>
<h2>Record</h2><div class="tw"><table><tr><th></th><th>Passes</th><th>Traps</th><th>Bolters</th><th>Wave-offs</th><th>Boarding</th><th>Grade avg</th><th>3-wire</th><th>Flight time</th></tr>%s%s%s%s</table></div>
<h2>Status</h2><div class="tw"><table>%s</table></div>
<h2>Last ten passes, newest first</h2><div>%s</div>
<h2>What the numbers show (past %d days)</h2>%s
<h2>Most common LSO remarks (all %d graded passes)</h2>%s
<h2>Case I pattern, median flown against the kneeboard (%d patterns)</h2><div class="tw"><table><tr>%s</tr><tr class="med">%s</tr></table></div>
<p class="m">Red is outside the kneeboard limits. The Pattern tab has every pass.</p>
<p style="margin-top:18px"><a class="btn" href="javascript:window.print()">Print this summary</a> &nbsp; %s</p>""" % (
        pr.box_style(overall, RATING), overall, " style='color:#1a1a1a'" if overall == "NEEDS QUAL" else "",
        "".join("<tr><td class='n'>%s</td><td>%s</td><td class='n'>%s</td><td class='n' style='color:%s'>%s</td></tr>" % (m, s_, res, RATING[r], r) for m, s_, res, r in lines),
        ps.BOARD_LAST,
        srow("Past %d days" % days, st_new, hrs_new), srow("All on record", st_all, hrs_all), srow("Day (Case I and II)", ps.stats(dayp), (0, 0, 0)), srow("Night (Case III)", ps.stats(nightp), (0, 0, 0)),
        "".join("<tr><td class='mu' style='width:230px'>%s</td><td class='n'>%s</td></tr>" % (esc(k), v) for k, v in facts),
        "".join(plink(p, cs, "../") for p in reversed(plist[-10:])), days,
        ("<ul class='pts'>%s</ul>" % "".join("<li>%s</li>" % x for x in points)) if points else "<p class='m'>Not enough passes in this period.</p>",
        graded_n, ("<ul class='pts'>%s</ul>" % "".join("<li><b>%s %s</b> on %d passes (%d%%)</li>" % (esc(k[0].capitalize()), esc(k[1]), c, round(100.0 * c / graded_n)) for k, c in remarks.most_common(5))) if remarks else "<p class='m'>No graded passes with remarks.</p>",
        len(pat), "".join("<th>%s<br>%s</th>" % (a, b) for _, _, _, _, a, b in pr.PAT_COLS), "".join(med),
        '<a class="btn" href="%sreport.html">Full report</a>' % img)

    # ---- training recommendations (operator 2026-12-18): pilots see them too. Kept for the command roll-up.
    recs_t = tr.recommend(plist, now, mrecent, mcount, cfg)
    ctx.setdefault("training", {})[cs] = recs_t
    training = tr.tab_html(recs_t)

    tabs = [("summary", "Summary report", summary), ("overview", "Overview", overview), ("training", "Training", training), ("traps", "Traps (%d)" % len(plist), traps), ("pattern", "Pattern", pattern),
            ("marshal", "Marshal (%d)" % len(recs), marshal), ("field", "Field landings (%d)" % len(landings), field), ("report", "Report", report)]
    body = "<h1>%s</h1><div class='sub'>F/A-18C &middot; %d passes on record since %s &middot; last pass %s</div><nav class='tabs'>%s</nav>%s" % (
        esc(label), len(plist), plist[0]["t"].strftime("%d %b %Y"), when(plist[-1]["t"]),
        "".join("<a href='#%s'%s>%s</a>" % (k, LSO if k in LSO_TABS else "", esc(t)) for k, t, _ in tabs), "".join("<section id='%s'%s>%s</section>" % (k, LSO if k in LSO_TABS else "", b) for k, _, b in tabs))
    open(os.path.join(out, "pilots", slug(cs) + ".html"), "w", encoding="utf-8").write(
        shell(label + " - VMFA-225 Pilot Records", "<a href='../index.html'>Squadron</a> &rsaquo; " + esc(label), body, "../"))
    return cs


def line_chart(labels, vals, ymax, step, fmt, colour="#58a6ff"):
    """One line over evenly spaced labels; None is a gap."""
    W, H, L, R, T, B = 900, 170, 40, 24, 10, 22
    x = lambda i: L + (W - L - R) * i / max(1, len(vals) - 1)
    y = lambda v: T + (H - T - B) * (1 - v / float(ymax))
    s = ['<svg viewBox="0 0 %d %d" width="100%%" xmlns="http://www.w3.org/2000/svg" font-family="Arial">' % (W, H)]
    v = 0
    while v <= ymax:
        s.append('<line x1="%d" y1="%.1f" x2="%d" y2="%.1f" stroke="#21262d"/><text x="%d" y="%.1f" font-size="10" fill="#6e7681" text-anchor="end">%s</text>' % (
            L, y(v), W - R, y(v), L - 6, y(v) + 3, fmt % v))
        v += step
    run = []
    for i, val in enumerate(list(vals) + [None]):
        if val is None:
            if len(run) > 1:
                s.append('<polyline points="%s" fill="none" stroke="%s" stroke-width="2"/>' % (" ".join(run), colour))
            run = []
        else:
            run.append("%.1f,%.1f" % (x(i), y(val)))
    for i, val in enumerate(vals):
        if val is not None:
            s.append('<circle cx="%.1f" cy="%.1f" r="3.5" fill="%s"><title>%s: %s</title></circle>' % (x(i), y(val), colour, esc(labels[i]), fmt % val))
        if i % max(1, len(vals) // 12) == 0:
            s.append('<text x="%.1f" y="%d" font-size="10" fill="#8b949e" text-anchor="middle">%s</text>' % (x(i), H - 5, esc(labels[i])))
    return "".join(s) + "</svg>"


def session_day(t):
    """The flying night a time belongs to: passes after midnight count with the evening before."""
    return (t - dt.timedelta(hours=6)).date()


def hours_by_month():
    """[(YYYY-MM, pilot name in the stats, hours)] from the nightly pilot stats."""
    out = []
    for fn in sorted(os.listdir(pr.PILOTS)) if os.path.isdir(pr.PILOTS) else []:
        m = re.match(r"(\d{4}-\d{2})-\d{2}\.json$", fn)
        if not m:
            continue
        try:
            d = pr.json.load(open(os.path.join(pr.PILOTS, fn), encoding="utf-8"))
        except ValueError:
            continue
        for p in (d.get("day") or {}).get("pilots") or []:
            out.append((m.group(1), (p.get("name") or "").lower(), p.get("hours") or 0))
    return out


def build_squadron(ctx, built, out, days):
    now, grp = ctx["now"], ctx["grp"]
    roster = gp.roster()
    names = {cs: label for cs, label, _, _ in roster}
    since = now - dt.timedelta(days=days)
    short = lambda cs: names.get(cs, cs).split("|")[-1].strip()
    link = lambda cs, anchor="", text=None: ("<a href='pilots/%s.html%s'>%s</a>" % (slug(cs), anchor, esc(text or names[cs]))) if cs in built else esc(text or names.get(cs, cs))
    f = lambda v, fmt: "-" if v is None else fmt % v
    cfg = ps.cq_config()
    flat = sorted(((cs, p) for cs, pl in grp.items() for p in pl), key=lambda x: x[1]["t"])
    every = [p for _, p in flat]
    tile = lambda v, lab, sub="": '<div class="tile"><b>%s</b><span>%s</span>%s</div>' % (v, esc(lab), "<i>%s</i>" % esc(sub) if sub else "")

    # ---- 1 readiness
    order = ["PASS", "NEEDS WORK", "FAIL", "NEEDS QUAL", "NOT ASSESSED"]
    rows, tally, cur = [], collections.Counter(), collections.Counter()
    for cs, plist in grp.items():
        st = ps.stats(plist)
        overall, _ = pr.assess(plist)
        d, n = ps.cq_progress(plist, cfg)
        ago = (now.date() - plist[-1]["t"].date()).days
        n30 = sum(1 for p in plist if p["t"] >= since)
        status, col = ("Current", "#3fb950") if ago <= 14 else ("Quiet", "#e8b400") if ago <= 30 else ("Lapsed", "#f85149")
        tally[overall] += 1
        cur[status] += 1
        cur["day"] += d >= cfg["day"]
        cur["night"] += n >= cfg["night"]
        cqc = lambda v, need: "<td class='nw'%s>%d of %d</td>" % (" style='color:#3fb950;font-weight:700'" if v >= need else "", min(v, need), need)
        rows.append(((order.index(overall), -(st["avg"] or 0)), "<tr><td class='n nw'>%s</td>%s<td>%s</td><td>%s</td>%s%s<td class='nw'>%s</td><td>%d</td><td>%d</td><td class='n' style='color:%s'>%s</td><td class='nw'>%s</td></tr>" % (
            link(cs), rating_cell(overall), f(st["avg"], "%.1f"), f(st["board_last"], "%.0f%%"), cqc(d, cfg["day"]), cqc(n, cfg["night"]),
            plist[-1]["t"].strftime("%d %b %Y"), ago, n30, col, status,
            ("<a href='pilots/%s.html#summary'>Summary</a> &middot; <a href='pilots/%s/report.html'>Full report</a>" % (slug(cs), slug(cs))) if cs in built else "<span class='mu'>-</span>")))
    none = [label for cs, label, _, _ in roster if cs not in grp]
    readiness = """<div class="tiles" style="margin-top:0">%s</div>
<div class="tw" style="margin-top:14px"><table><tr><th>Pilot</th><th>Rating</th><th>Grade avg</th><th>Boarding</th><th>CQ day</th><th>CQ night</th><th>Last pass</th><th>Days since</th><th>Passes, past %d days</th><th>Currency</th><th>Reports</th></tr>%s</table></div>
<p class="m">Rating is the lowest of: grade average of the last 10 passes, boarding rate over the last %d attempts (traps and bolters), cut share over every pass; a pilot with no pass in the past 30 days is NEEDS QUAL whatever the lines say. Grade avg here is all passes. Currency: Current is a pass in the past 14 days, Quiet 15 to 30 days, Lapsed more than 30. CQ counts traps since %s.</p>
<p class="m"><b>On the roster with no pass on record:</b> %s.</p>""" % (
        "".join([tile(len(grp), "Pilots with passes"), tile(cur["Current"], "Current", "pass in the past 14 days"), tile(cur["Quiet"], "Quiet", "15 to 30 days"),
                 tile(cur["Lapsed"], "Lapsed", "more than 30 days"), tile(cur["day"], "CQ day complete", "%d traps" % cfg["day"]), tile(cur["night"], "CQ night complete", "%d Case III traps" % cfg["night"]),
                 tile(tally["PASS"], "Pass"), tile(tally["NEEDS WORK"], "Needs work"), tile(tally["FAIL"], "Fail"),
                 tile(tally["NEEDS QUAL"], "Needs qual", "no pass in %d days" % pr.QUAL_DAYS)]),
        days, "".join(r for _, r in sorted(rows, key=lambda x: x[0])), ps.BOARD_LAST, dt.date.fromisoformat(cfg["since"]).strftime("%d %b %Y"),
        esc(", ".join(none)) or "none")

    # ---- 2 squadron trend, by week (Monday)
    monday = lambda t: t.date() - dt.timedelta(days=t.weekday())
    wk = collections.defaultdict(list)
    for cs, p in flat:
        wk[monday(p["t"])].append((cs, p))
    weeks, w = [], min(wk)
    while w <= monday(now):
        weeks.append(w)
        w += dt.timedelta(days=7)
    for i in range(len(weeks) - 1, 3, -1):   # start after the last gap of four empty weeks (a few old board passes sit months earlier)
        if not any(x in wk for x in weeks[i - 4:i]):
            weeks = weeks[i:]
            break
    wst = [ps.stats([p for _, p in wk.get(w, [])]) for w in weeks]
    labs = [w.strftime("%d %b") for w in weeks]
    trow = "".join("<tr><td class='nw'>%s</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td><td>%s</td><td>%s</td></tr>" % (
        w.strftime("%d %b %Y"), len({cs for cs, _ in wk.get(w, [])}), st["n"], st["traps"], st["bolters"], st["wos"], f(st["boarding"], "%.0f%%"), f(st["avg"], "%.2f"))
        for w, st in reversed(list(zip(weeks, wst))) if st["n"])
    tot, tot30 = ps.stats(every), ps.stats([p for p in every if p["t"] >= since])
    trendsec = """<div class="tiles" style="margin-top:0">%s</div>
<h2>Grade average by week</h2>%s<h2>Boarding rate by week</h2>%s<h2>Passes by week</h2>%s
<h2>Week by week</h2><div class="tw"><table><tr><th>Week starting</th><th>Pilots</th><th>Passes</th><th>Traps</th><th>Bolters</th><th>Wave-offs</th><th>Boarding</th><th>Grade avg</th></tr>%s</table></div>
<p class="m">Every roster pilot's passes together, from the week of %s. A week with no flying is a gap in the line.</p>""" % (
        "".join(tile(a, lab, "all: %s" % b) for lab, a, b in (
            ("Passes, past %d days" % days, tot30["n"], tot["n"]), ("Grade average", f(tot30["avg"], "%.2f"), f(tot["avg"], "%.2f")),
            ("Boarding rate", f(tot30["boarding"], "%.0f%%"), f(tot["boarding"], "%.0f%%")), ("3-wire", f(tot30["three"], "%.0f%%"), f(tot["three"], "%.0f%%")))),
        line_chart(labs, [st["avg"] for st in wst], 5, 1, "%.1f"), line_chart(labs, [st["boarding"] for st in wst], 100, 25, "%d%%", "#3fb950"),
        line_chart(labs, [st["n"] or None for st in wst], max(10, (max(st["n"] for st in wst) // 10 + 1) * 10), 10, "%d", "#e8b400"), trow, weeks[0].strftime("%d %b %Y"))

    # ---- 3 common faults
    graded = [(cs, p) for cs, p in flat if (p.get("comments") or "").strip() and not p.get("manual")]
    g30 = [x for x in graded if x[1]["t"] >= since]
    c_all, c_30 = pr.lso_faults([p for _, p in graded]), pr.lso_faults([p for _, p in g30])
    who = collections.defaultdict(collections.Counter)
    for cs, p in graded:
        for k in pr.lso_faults([p]):
            who[k][cs] += 1
    top = c_all.most_common(12)
    frow = "".join("<tr><td class='n'>%s %s</td><td>%d</td><td>%d%%</td><td style='width:22%%'><div class='bar' style='margin-top:5px'><div style='width:%d%%;background:#58a6ff'></div></div></td><td>%d</td><td>%d%%</td><td>%d</td><td>%s</td></tr>" % (
        esc(k[0].capitalize()), esc(k[1]), n, round(100.0 * n / len(graded)), round(100.0 * n / top[0][1]), c_30.get(k, 0), round(100.0 * c_30.get(k, 0) / len(g30)) if g30 else 0,
        len(who[k]), ", ".join("%s (%d)" % (link(cs, text=short(cs)), m) for cs, m in who[k].most_common(3))) for k, n in top)
    where = collections.Counter()
    for (word, wh), n in c_all.items():
        where[wh] += n
    pat = pr.flown([p for _, p in flat])
    prow = []
    for k, i, key, fmt, name, target in pr.PAT_COLS:
        vals = [v for v in (pr.pat_value(p, k, i) for p in pat) if v is not None]
        if not vals:
            continue
        lo, hi, slack = pr.PAT_LIMITS[key]
        under, over = sum(1 for v in vals if v < lo - slack), sum(1 for v in vals if v > hi + slack)
        share = 100.0 * (under + over) / len(vals)
        prow.append((share, "<tr><td class='n'>%s</td><td>%s</td><td>%d</td><td>%s</td><td%s>%d%%</td><td>%d</td><td>%d</td></tr>" % (
            esc(name if key != "abeam_nm" else "Abeam distance"), esc(target), len(vals), fmt % statistics.median(vals), " class='bad'" if share >= 50 else "", round(share), under, over)))
    faults = """<p class="m" style="margin-top:0">What Paddles wrote most often, across %d graded passes by every pilot (%d in the past %d days). A pass counts once for each remark.</p>
<div class="tw"><table><tr><th>LSO remark</th><th>Passes</th><th>Share</th><th></th><th>Past %d days</th><th>Share</th><th>Pilots</th><th>Most often</th></tr>%s</table></div>
<p class="m">By part of the groove, all remarks: %s.</p>
<h2>Case I pattern against the kneeboard, whole squadron</h2><div class="tw"><table><tr><th>Point</th><th>Kneeboard</th><th>Patterns</th><th>Median flown</th><th>Outside limits</th><th>Under</th><th>Over</th></tr>%s</table></div>
<p class="m">Outside limits is more than 100 ft off (initial, break, abeam), 50 ft (the 90 and the 45), outside 1.0-1.5 nm abeam, or outside 15-18 s in the groove. Worst first.</p>""" % (
        len(graded), len(g30), days, days, frow, ", ".join("%s %d" % (esc(k), n) for k, n in where.most_common()), "".join(r for _, r in sorted(prow, key=lambda x: -x[0])))

    # ---- 4 sessions
    sess = collections.defaultdict(list)
    for cs, p in flat:
        sess[session_day(p["t"])].append((cs, p))
    checkins = collections.Counter(session_day(r["checkin"]) for r in ctx["recs"])
    srow = []
    for day in sorted(sess, reverse=True):
        items = sess[day]
        st = ps.stats([p for _, p in items])
        scored = [(gp.points(p), cs, p) for cs, p in items if gp.points(p) is not None]
        best = max(scored, key=lambda x: x[0]) if scored else None
        cells = "<td class='nw'>%s</td><td>%s</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td><td>%s</td><td>%s</td><td class='nw'>%s</td><td>%d</td>" % (
            day.strftime("%a %d %b %Y"), esc(", ".join(sorted({p.get("rig") or "board" for _, p in items}))), len({cs for cs, _ in items}), st["n"], st["traps"], st["bolters"], st["wos"],
            f(st["boarding"], "%.0f%%"), f(st["avg"], "%.2f"), ("%s %s" % (pr.pill(best[2], " s"), esc(short(best[1])))) if best else "-", checkins.get(day, 0))
        by = collections.defaultdict(list)
        for cs, p in items:
            by[cs].append(p)
        per = "".join("<tr><td class='n nw'>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>" % (
            link(cs), "".join(plink(p, cs, "", " s") for p in pl), f(ps.stats(pl)["avg"], "%.1f"), f(ps.stats(pl)["boarding"], "%.0f%%")) for cs, pl in sorted(by.items(), key=lambda x: -(ps.stats(x[1])["avg"] or 0)))
        passes = "".join("<tr><td class='nw'>%s</td><td class='nw'>%s</td><td>%s</td><td class='nw'>%s %s</td><td>%s</td><td>%s</td><td class='c'>%s</td></tr>" % (
            p["t"].strftime("%H:%M"), link(cs, "#traps/p" + p["t"].strftime("%Y%m%d%H%M%S"), short(cs)), esc(p.get("case") or ("III" if p.get("case3") else "-")), plink(p, cs, "", " s"), esc(pr.RESULT[p["outcome"]]),
            esc(pr.grade_text(p)), p.get("wire") or "-", esc(p.get("comments") or "")) for cs, p in items)
        srow.append("""<tr class='row'>%s</tr><tr class='det'><td colspan='11'><div class="cap" style="margin-top:0">By pilot, best average first</div><table><tr><th>Pilot</th><th>Passes</th><th>Grade avg</th><th>Boarding</th></tr>%s</table>
<div class="cap">Every pass</div><table><tr><th>Time</th><th>Pilot</th><th>Case</th><th>Result</th><th>Grade</th><th>Wire</th><th>LSO remark</th></tr>%s</table></td></tr>""" % (cells, per, passes))
    sessions = """<p class="m" style="margin-top:0">One row for each flying night (%d on record). Click a night for who flew and every pass; a pilot's name on a pass opens its card. Passes after midnight count with the evening before.</p>
<div class="tw"><table><tr><th>Night</th><th>Server</th><th>Pilots</th><th>Passes</th><th>Traps</th><th>Bolters</th><th>Wave-offs</th><th>Boarding</th><th>Grade avg</th><th>Best pass</th><th>Marshal check-ins</th></tr>%s</table></div>""" % (len(sess), "".join(srow))

    # ---- 5 leaderboards
    MIN = 5
    def board(title, note, items, fmt):
        items = sorted(items, key=lambda x: -x[1])[:5]
        return '<div class="panel"><b style="color:var(--ink)">%s</b><div class="m" style="margin:2px 0 6px">%s</div><table>%s</table></div>' % (
            esc(title), esc(note), "".join("<tr><td class='mu' style='width:22px'>%d</td><td class='n'>%s</td><td class='n' style='text-align:right'>%s</td><td class='mu nw' style='text-align:right'>%s</td></tr>" % (
                i + 1, link(cs, text=short(cs)), fmt % v, esc(extra)) for i, (cs, v, extra) in enumerate(items)) or "<tr><td class='mu'>Nobody qualifies yet.</td></tr>")
    def streak(plist):
        best = run = 0
        for p in plist:
            v = gp.points(p)
            if v is None:
                continue
            run = run + 1 if v >= 4 else 0
            best = max(best, run)
        return best
    S = {cs: ps.stats(pl) for cs, pl in grp.items()}
    wired = lambda pl: [p for p in pl if p["outcome"] == "trap" and p.get("wire")]
    improved = []
    for cs, pl in grp.items():
        new = [gp.points(p) for p in pl if p["t"] >= since and gp.points(p) is not None]
        old = [gp.points(p) for p in pl if p["t"] < since and gp.points(p) is not None]
        if len(new) >= 3 and len(old) >= 3:
            improved.append((cs, statistics.mean(new) - statistics.mean(old), "%.1f to %.1f" % (statistics.mean(old), statistics.mean(new))))
    leaders = '<p class="m" style="margin-top:0">All passes on record. A pilot needs %d passes to appear on a rate or average board.</p><div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(330px,1fr));gap:12px">%s</div>' % (MIN, "".join([
        board("Top grade average", "5 is a perfect pass", [(cs, st["avg"], "%d passes" % st["n"]) for cs, st in S.items() if st["n"] >= MIN and st["avg"] is not None], "%.2f"),
        board("Best boarding rate", "traps out of the last %d traps plus bolters" % ps.BOARD_LAST, [(cs, st["board_last"], "%d of %d" % (st["board_traps"], st["board_of"])) for cs, st in S.items() if st["traps"] + st["bolters"] >= MIN], "%.0f%%"),
        board("Most 3-wires", "share of traps on the target wire", [(cs, st["three"], "%d of %d traps" % (sum(1 for p in wired(grp[cs]) if p["wire"] == 3), len(wired(grp[cs])))) for cs, st in S.items() if len(wired(grp[cs])) >= MIN], "%.0f%%"),
        board("Longest run of OK passes", "graded OK or better in a row", [(cs, streak(pl), "") for cs, pl in grp.items() if streak(pl) >= 2], "%d"),
        board("Most improved", "grade average, past %d days against before" % days, improved, "%+.2f"),
        board("Most traps", "all on record", [(cs, st["traps"], "%d passes" % st["n"]) for cs, st in S.items() if st["traps"]], "%d"),
        board("Most active, past %d days" % days, "passes flown", [(cs, n, "") for cs, n in ((cs, sum(1 for p in pl if p["t"] >= since)) for cs, pl in grp.items()) if n], "%d"),
        board("Night traps", "Case III traps on record", [(cs, n, "") for cs, n in ((cs, sum(1 for p in pl if p["outcome"] == "trap" and ps.is_night(p))) for cs, pl in grp.items()) if n], "%d")]))

    # ---- 6 participation
    months = sorted({p["t"].strftime("%Y-%m") for p in every})
    mlab = [dt.date(int(m[:4]), int(m[5:]), 1).strftime("%b %Y") for m in months]
    hrs = hours_by_month()
    hmonths = sorted({m for m, _, _ in hrs})
    prow = []
    for cs, pl in sorted(grp.items(), key=lambda x: -len(x[1])):
        cnt = collections.Counter(p["t"].strftime("%Y-%m") for p in pl)
        hh = collections.Counter()
        for m, nm, h in hrs:
            if short(cs).lower() in nm:
                hh[m] += h
        prow.append("<tr><td class='n nw'>%s</td>%s<td class='n'>%d</td><td class='gap'></td>%s<td class='n'>%s</td><td>%d</td></tr>" % (
            link(cs), "".join("<td%s>%s</td>" % ("" if cnt[m] else " class='mu'", cnt[m] or "-") for m in months), len(pl),
            "".join("<td%s>%s</td>" % ("" if hh[m] else " class='mu'", ("%.1f" % hh[m]) if hh[m] else "-") for m in hmonths), ("%.1f" % sum(hh.values())) if hh else "-",
            len({session_day(p["t"]) for p in pl})))
    mtot = collections.Counter(p["t"].strftime("%Y-%m") for p in every)
    mpil = {m: len({cs for cs, p in flat if p["t"].strftime("%Y-%m") == m}) for m in months}
    part = """<div class="tiles" style="margin-top:0">%s</div>
<div class="tw" style="margin-top:14px"><table><tr><th></th><th colspan="%d" class="grp">Carrier passes</th><th></th><th colspan="%d" class="grp">Flight hours (all flying)</th><th></th></tr>
<tr><th>Pilot</th>%s<th>Total</th><th></th>%s<th>Total</th><th>Nights at the boat</th></tr>%s</table></div>
<p class="m">Flight hours come from the server's own pilot statistics%s, matched on the pilot's name; a dash means none recorded under that name.</p>
<p class="m"><b>On the roster with no pass on record:</b> %s.</p>""" % (
        "".join(tile("%d" % mtot[m], "Passes, %s" % lab, "%d pilot%s" % (mpil[m], "" if mpil[m] == 1 else "s")) for m, lab in zip(months, mlab)),
        len(months) + 1, len(hmonths) + 1, "".join("<th>%s</th>" % esc(x) for x in mlab),
        "".join("<th>%s</th>" % dt.date(int(m[:4]), int(m[5:]), 1).strftime("%b %Y") for m in hmonths), "".join(prow),
        (" (%s to %s)" % (hmonths[0], hmonths[-1])) if hmonths else "", esc(", ".join(none)) or "none")

    # ---- 7 day against night
    dayp, nightp = [p for p in every if not ps.is_night(p)], [p for p in every if ps.is_night(p)]
    def dn(label, pl):
        st = ps.stats(pl)
        return "<tr><td class='n'>%s</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td></tr>" % (
            label, st["n"], st["traps"], st["bolters"], st["wos"], f(st["boarding"], "%.0f%%"), f(st["avg"], "%.2f"), f(st["three"], "%.0f%%"),
            ", ".join("%s %s (%d)" % (esc(k[0]), esc(k[1]), n) for k, n in pr.lso_faults([p for p in pl if not p.get("manual")]).most_common(3)) or "-")
    drow = []
    for cs, pl in grp.items():
        a, b = ps.stats([p for p in pl if not ps.is_night(p)]), ps.stats([p for p in pl if ps.is_night(p)])
        d, n = ps.cq_progress(pl, cfg)
        gap = (b["avg"] - a["avg"]) if a["avg"] is not None and b["avg"] is not None else None
        drow.append((-b["n"], "<tr><td class='n nw'>%s</td><td>%d</td><td>%s</td><td>%s</td><td class='gap'></td><td>%d</td><td>%d</td><td>%s</td><td>%s</td><td class='gap'></td><td%s>%s</td><td class='nw'%s>%d of %d</td></tr>" % (
            link(cs), a["n"], f(a["avg"], "%.1f"), f(a["boarding"], "%.0f%%"), b["n"], b["traps"], f(b["avg"], "%.1f"), f(b["boarding"], "%.0f%%"),
            " class='bad'" if gap is not None and gap <= -0.5 else "", f(gap, "%+.1f"), " style='color:#3fb950;font-weight:700'" if n >= cfg["night"] else "", min(n, cfg["night"]), cfg["night"])))
    never = [short(cs) for cs, pl in grp.items() if not any(ps.is_night(p) for p in pl)]
    daynight = """<div class="tw"><table><tr><th></th><th>Passes</th><th>Traps</th><th>Bolters</th><th>Wave-offs</th><th>Boarding</th><th>Grade avg</th><th>3-wire</th><th>Most common remarks</th></tr>%s%s</table></div>
<h2>By pilot</h2><div class="tw"><table><tr><th></th><th colspan="3" class="grp">Day (Case I and II)</th><th></th><th colspan="4" class="grp">Night (Case III)</th><th></th><th></th><th></th></tr>
<tr><th>Pilot</th><th>Passes</th><th>Grade avg</th><th>Boarding</th><th></th><th>Passes</th><th>Traps</th><th>Grade avg</th><th>Boarding</th><th></th><th>Night less day</th><th>CQ night</th></tr>%s</table></div>
<p class="m">Night less day is the night grade average minus the day one; red is half a point or more worse at night. <b>No Case III pass on record:</b> %s.</p>""" % (
        dn("Day (Case I and II)", dayp), dn("Night (Case III)", nightp), "".join(r for _, r in sorted(drow, key=lambda x: x[0])), esc(", ".join(never)) or "none")

    # ---- Marshal report (operator 2026-12-17: "add a marshall report section")
    recs, events = ctx["recs"], ctx["events"]
    canon = {a: cs for cs, _, _, al in roster for a in al if cs}
    key = lambda name: canon.get((name or "").lower(), (name or "").lower())
    who_m = lambda name: link(key(name), "#marshal") if key(name) in names else esc(name or "?")
    r30 = [r for r in recs if r["checkin"] >= since]
    acc, acc30 = mr.accuracy(events), mr.accuracy([e for e in events if e[0] >= since])
    said = collections.Counter(m for _, _, m, _ in events)
    rate = lambda c: ("%d%%" % round(100.0 * c["answered"] / c["heard"])) if c["heard"] else "-"
    mtiles = "".join(tile(a, lab, "all: %s" % b) for lab, a, b in (
        ("Check-ins, past %d days" % days, len(r30), len(recs)),
        ("Case I / II / III", " / ".join(str(sum(1 for r in r30 if r["case"] == c)) for c in ("I", "II", "III")), " / ".join(str(sum(1 for r in recs if r["case"] == c)) for c in ("I", "II", "III"))),
        ("Followed by a pass", sum(1 for r in r30 if r["pass"]), sum(1 for r in recs if r["pass"])),
        ("Calls Marshal heard", acc30["heard"], acc["heard"]), ("Answered", rate(acc30), rate(acc)), ("Not understood", acc30["miss"], acc["miss"]),
        ("Ignored, not for Marshal", acc30["ignored"], acc["ignored"])))
    per = collections.defaultdict(list)
    for r in recs:
        per[key(r["callsign"])].append(r)
    evc = collections.defaultdict(collections.Counter)
    for t, rig, m, o in events:
        if o.get("callsign"):
            evc[key(o["callsign"])][m] += 1
    mrow = []
    for k, rl in sorted(per.items(), key=lambda x: -len(x[1])):
        pts = [gp.points(r["pass"]) for r in rl if r["pass"] and gp.points(r["pass"]) is not None]
        c = evc[k]
        mrow.append("<tr><td class='n nw'>%s</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td><td>%d</td><td class='nw'>%s</td><td>%d</td><td>%s</td><td>%d</td><td>%d</td><td>%d</td></tr>" % (
            who_m(rl[0]["callsign"]), len(rl), sum(1 for r in rl if r["checkin"] >= since), *[sum(1 for r in rl if r["case"] == x) for x in ("I", "II", "III")],
            max(r["checkin"] for r in rl).strftime("%d %b %Y"), sum(1 for r in rl if r["pass"]), ("%.1f" % statistics.mean(pts)) if pts else "-",
            c["Marshal: readback correct"], c["Marshal: readback wrong"], c["Marshal intent miss"]))
    quiet = [short(cs) for cs in grp if cs not in per]

    def mcard(r, cells, span):
        """A check-in's row; it opens the Marshal card (the overhead diagram) when the pilot's page drew one."""
        rel = "pilots/%s/marshal-%s.png" % (slug(key(r["callsign"])), r["checkin"].strftime("%Y%m%d-%H%M%S"))
        if os.path.exists(os.path.join(out, rel.replace("/", os.sep))):
            return "<tr class='row'>%s</tr><tr class='det'><td colspan='%d'><img class='card' data-src='%s' alt='Marshal card'></td></tr>" % (cells, span, rel)
        return "<tr class='plain'>%s</tr>" % cells
    c3 = []
    for r in reversed([r for r in recs if r["case"] == "III"]):
        p = r["pass"]
        yes = lambda v: "<td style='color:#3fb950'>%s</td>" % v.strftime("%H:%M") if v else "<td class='mu'>-</td>"
        hold = mr.mins(r["hold"], r["commence"])
        c3.append(mcard(r, "<td class='nw'>%s</td><td>%s</td><td class='n nw'>%s</td><td>%s</td>%s%s%s%s%s<td>%s</td><td class='nw'>%s</td>" % (
            when(r["checkin"]), esc(r["rig"]), who_m(r["callsign"]), ("angels %s" % r["angels"]) if r["angels"] else "-",
            yes(r["hold"]), yes(r["commence"]), yes(r["platform"]), yes(r["dirty"]), yes(r["handoff"]), ("%d min" % round(hold)) if hold is not None else "-",
            ("%s %s, %d min after check-in" % (plink(p, key(r["callsign"]), "", " s") if key(r["callsign"]) in built else pr.pill(p, " s"), esc(pr.grade_text(p)), round((p["t"] - r["checkin"]).total_seconds() / 60))) if p else "<span class='mu'>no pass within 25 min</span>"), 11))
    lrow = []
    for r in reversed(recs):
        p = r["pass"]
        lrow.append(mcard(r, "<td class='nw'>%s</td><td>%s</td><td class='n nw'>%s</td><td>%s</td><td>%s</td><td>%s</td><td class='nw'>%s</td>" % (
            when(r["checkin"]), esc(r["rig"]), who_m(r["callsign"]), esc(r["case"] or "-"), r["position"] or "-", ("angels %s" % r["angels"]) if r["angels"] else "-",
            ("%s %s, %d min later" % (plink(p, key(r["callsign"]), "", " s") if key(r["callsign"]) in built else pr.pill(p, " s"), esc(pr.grade_text(p)), round((p["t"] - r["checkin"]).total_seconds() / 60))) if p else "<span class='mu'>no pass within 25 min</span>"), 7))
    miss = [(t, rig, o) for t, rig, m, o in events if m == "Marshal intent miss"]
    xrow = "".join("<tr><td class='nw'>%s</td><td>%s</td><td class='nw'>%s</td><td>%s</td></tr>" % (when(t), esc(rig), who_m(o.get("callsign")), esc(o.get("text") or "")) for t, rig, o in reversed(miss[-25:]))
    marshalsec = """<div class="tiles" style="margin-top:0">%s</div><p class="m">Large number: past %d days. Small number: everything on record since %s. Answered is Marshal's replies against the calls it heard.</p>
<h2>By pilot</h2><div class="tw"><table><tr><th></th><th colspan="2" class="grp">Check-ins</th><th colspan="3" class="grp">By case</th><th></th><th colspan="2" class="grp">Pass that followed</th><th colspan="2" class="grp">BRC readbacks</th><th></th></tr>
<tr><th>Pilot</th><th>All</th><th>Past %d days</th><th>I</th><th>II</th><th>III</th><th>Last check-in</th><th>Passes</th><th>Grade avg</th><th>Correct</th><th>Wrong</th><th>Calls not understood</th></tr>%s</table></div>
<p class="m">A pilot's name opens their Marshal cards. <b>Flew the boat with no Marshal check-in on record:</b> %s.</p>
<h2>Case III approaches, step by step</h2><div class="tw"><table><tr><th>Checked in</th><th>Server</th><th>Pilot</th><th>Assigned</th><th>In the hold</th><th>Commence</th><th>Platform</th><th>Dirty up</th><th>To Paddles</th><th>Time in hold</th><th>Pass that followed</th></tr>%s</table></div>
<p class="m">Click an approach for its Marshal diagram. A time is when Marshal logged that step; a dash means Marshal never logged it for that approach.</p>
<h2>Every check-in</h2><div class="tw"><table><tr><th>Checked in</th><th>Server</th><th>Pilot</th><th>Case</th><th>Stack position</th><th>Assigned</th><th>Pass that followed</th></tr>%s</table></div>
<p class="m">All %d, newest first. Click a check-in for its Marshal diagram: the track from above and the stack. The coloured square opens the pass that followed.</p>
<h2>Calls Marshal did not understand</h2><div class="tw"><table><tr><th>When</th><th>Server</th><th>Pilot</th><th>What Marshal heard</th></tr>%s</table></div>
<p class="m">The latest 25 of %d, as the speech recognition wrote them. These are Marshal's misses, not the pilot's.</p>""" % (
        mtiles, days, min(r["checkin"] for r in recs).strftime("%d %b %Y") if recs else "-", days, "".join(mrow) or "<tr><td colspan='12' class='mu'>No check-ins on record.</td></tr>",
        esc(", ".join(quiet)) or "none", "".join(c3) or "<tr><td colspan='11' class='mu'>No Case III check-ins on record.</td></tr>", "".join(lrow), len(recs),
        xrow or "<tr><td colspan='4' class='mu'>None.</td></tr>", len(miss))

    tabs = [("trend", "Trend", trendsec), ("faults", "Common faults", faults), ("sessions", "Sessions (%d)" % len(sess), sessions), ("marshal", "Marshal (%d)" % len(recs), marshalsec),
            ("leaders", "Leaderboards", leaders), ("participation", "Participation", part), ("daynight", "Day against night", daynight)]
    body = "<h1>Squadron reports</h1><div class='sub'>%d pilots &middot; %d passes on record since %s &middot; last pass %s</div><nav class='tabs'>%s</nav>%s" % (
        len(grp), len(every), every[0]["t"].strftime("%d %b %Y"), when(every[-1]["t"]),
        "".join("<a href='#%s'%s>%s</a>" % (k, LSO if k in LSO_TABS else "", esc(t)) for k, t, _ in tabs), "".join("<section id='%s'%s>%s</section>" % (k, LSO if k in LSO_TABS else "", b) for k, _, b in tabs))
    open(os.path.join(out, "squadron.html"), "w", encoding="utf-8").write(shell("Squadron reports - VMFA-225 Pilot Records", "<a href='index.html'>Greenie board</a> &rsaquo; Squadron reports", body, ""))
    return readiness   # shown on the command page (build_command), not here


# The status page's switch table: live from /api/switch (pilot-site/functions/_middleware.js). On the local preview
# there is no such address, so the section simply stays hidden.
SWITCH_HTML = """<div id="swoff" class="m">The switch table is live on the website only; it is not part of the local preview.</div>
<div id="sw" style="display:none"><div id="swnote" class="m"></div><div class="tw"><table id="swt"></table></div>
<h2>Switch log</h2><div class="tw"><table id="swl"></table></div>
<p class="m">A switch stops every controller on that server and starts the other region's; it takes a minute or two. The dev box carries it out, so it must be running. If squadron pilots are flying on that server you are asked to confirm a second time.</p></div>"""

SWITCH_JS = """
(function(){var E=function(s){return String(s==null?'':s).replace(/[&<>"]/g,function(c){return{'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]})};
var cap=function(s){return s.charAt(0).toUpperCase()+s.slice(1)},T=function(t){return new Date(t*1000).toLocaleString([], {day:'2-digit',month:'short',hour:'2-digit',minute:'2-digit'})};
function post(path,body){return fetch(path,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)}).then(function(r){return r.json().then(function(j){j.http=r.status;return j})})}
function draw(d){document.getElementById('sw').style.display='';document.getElementById('swoff').style.display='none';var st=d.state||{rigs:{}},q=d.queue||[];
document.getElementById('swnote').innerHTML=d.fresh?'Live from the dev box, as of '+T(st.at)+'.':'<b class="bad">The dev box has not reported for over 10 minutes. Switching is off until it does.</b>';
var h='<tr><th>Server</th><th>Running now</th><th>Squadron pilots flying</th><th>Switch to</th><th></th></tr>';
Object.keys(st.rigs).sort().forEach(function(k){var r=st.rigs[k],p=q.filter(function(x){return x.rig===k})[0];
var cur=(r.current||[]).map(cap).join(', ')||'nothing';var opts=(r.regions||[]).filter(function(x){return !(r.current.length===1&&r.current[0]===x)}).map(function(x){return '<option value="'+x+'">'+cap(x)+'</option>'}).join('');
h+='<tr><td class="n">'+E(r.label)+'</td><td>'+(r.online?E(cur)+' <span class="mu">('+r.running+' roles)</span>':'<span class="bad">offline</span>')+'</td><td>'+((r.flying||[]).length?'<b class="bad">'+E(r.flying.join(', '))+'</b>':'<span class="mu">none</span>')+'</td>';
if(p)h+='<td colspan="2">'+(p.status==='queued'?'Waiting for the dev box':'<b>Switching now</b>')+' to '+E(cap(p.region))+', asked by '+E(p.by)+(p.status==='queued'?' &nbsp;<a href="#" data-cancel="'+p.id+'">cancel</a>':'')+'</td></tr>';
else if(!d.fresh||!r.online||!opts)h+='<td colspan="2" class="mu">not available</td></tr>';
else h+='<td><select id="sel-'+k+'">'+opts+'</select></td><td><a class="btn" href="#" data-rig="'+k+'">Switch</a></td></tr>';});
document.getElementById('swt').innerHTML=h;
var l='<tr><th>Asked</th><th>By</th><th>Server</th><th>From</th><th>To</th><th>Result</th></tr>';(d.log||[]).forEach(function(x){l+='<tr><td class="nw">'+T(x.at)+'</td><td>'+E(x.by)+'</td><td>'+E(x.label)+'</td><td>'+E((x.from||[]).map(cap).join(', ')||'-')+'</td><td>'+E(cap(x.region))+'</td><td>'+(x.status==='done'?'<b style="color:#3fb950">Done</b> ':'<b class="bad">Failed</b> ')+E(x.message)+'</td></tr>'});
document.getElementById('swl').innerHTML=(d.log||[]).length?l:'<tr><td class="mu">No switches yet.</td></tr>';
window._sw=d;clearTimeout(window._swt);window._swt=setTimeout(load,q.length?10000:60000)}
function load(){fetch('/api/switch').then(function(r){return r.ok?r.json():null}).then(function(d){if(d)draw(d)}).catch(function(){})}
document.addEventListener('click',function(e){var a=e.target.closest('a[data-rig],a[data-cancel]');if(!a)return;e.preventDefault();
if(a.dataset.cancel){post('/api/switch/cancel',{id:a.dataset.cancel}).then(function(j){if(j.error)alert(j.error);load()});return}
var k=a.dataset.rig,r=window._sw.state.rigs[k],to=document.getElementById('sel-'+k).value;
if(!confirm('Switch '+r.label+' to '+cap(to)+'?\\n\\nEvery controller on that server stops and the '+cap(to)+' controllers start. It takes a minute or two.'))return;
post('/api/switch',{rig:k,region:to}).then(function(j){if(j.needConfirm){if(confirm('PILOTS ARE FLYING on '+r.label+': '+j.flying.join(', ')+'.\\n\\nThey will lose every controller mid-flight. Switch anyway?'))return post('/api/switch',{rig:k,region:to,confirm:true});return {}}return j})
.then(function(j){if(j&&j.error)alert(j.error);load()})});
load()})();
"""

LAUNCHER = "http://127.0.0.1:7000"   # the dev box's own Readback launcher; it already gathers every rig


def _get(path, timeout=40):
    import json
    import urllib.request
    with urllib.request.urlopen(LAUNCHER + path, timeout=timeout) as r:
        return json.loads(r.read().decode("utf-8", "replace"))


def training_rollup(ctx, built):
    """Command's view of the training recommendations: each focus area and who it is flagged for, then each pilot's top items."""
    names = {cs: label for cs, label, _, _ in gp.roster()}
    who = lambda cs: ("<a href='pilots/%s.html#training'>%s</a>" % (slug(cs), esc(names.get(cs, cs).split("|")[-1].strip()))) if cs in built else esc(cs)
    areas, titles = collections.defaultdict(list), {}
    for cs, items in ctx.get("training", {}).items():
        for i, it in enumerate(items):
            key = it["key"]
            areas[key].append((i >= tr.SHOW, cs))
            titles.setdefault(key, it["title"].split(",")[0])
    arow = "".join("<tr><td class='n'>%s</td><td>%d</td><td>%s</td></tr>" % (
        esc(titles[k]), len(v), ", ".join(who(cs) + (" <span class='mu'>(also noted)</span>" if later else "") for later, cs in sorted(v, key=lambda x: (x[0], names.get(x[1], x[1])))))
        for k, v in sorted(areas.items(), key=lambda kv: -len(kv[1])))
    prow = "".join("<tr><td class='n nw'>%s</td><td>%s</td></tr>" % (who(cs), " &middot; ".join(esc(it["title"]) for it in items[:tr.SHOW]) or "<span class='mu'>nothing flagged</span>")
                   for cs, items in sorted(ctx.get("training", {}).items(), key=lambda kv: names.get(kv[0], kv[0])))
    return """<p class="m" style="margin-top:0">From each pilot's Training tab (pilots see their own). Fixed rules over the last %d graded passes and %d Case I patterns; suggestions only, the LSO decides.</p>
<h2>Focus areas across the squadron</h2><div class="tw"><table><tr><th>Focus area</th><th>Pilots</th><th>Who</th></tr>%s</table></div>
<h2>Each pilot's top %d</h2><div class="tw"><table><tr><th>Pilot</th><th>Focus areas, most important first</th></tr>%s</table></div>""" % (
        tr.WINDOW, tr.PAT_WINDOW, arow or "<tr><td colspan='3' class='mu'>Nothing flagged.</td></tr>", tr.SHOW, prow)


def build_command(out, readiness, training=""):
    """command.html, command only (operator 2026-12-17: "put the command only reports and readback under a command only
    tab"): pilot readiness with each pilot's reports, the Readback fleet, and the region switch.
    The fleet tab is a read-only snapshot of the Readback fleet for command (operator 2026-12-17: "build the status
    page, command only"). A copy of what the launcher's fleet page knows, taken when the site is built; nothing on the
    LAN is reachable from the page and it has no controls. No addresses, process ids or clock readings are written, so
    the page only changes (and is only uploaded again) when the fleet's state does."""
    dot = lambda ok, lab, note="": '<span class="st"><i style="background:%s"></i>%s%s</span>' % (
        "#3fb950" if ok is True else "#8b949e" if ok is None else "#f85149", esc(lab), (" <span class='mu'>%s</span>" % esc(note)) if note else "")
    def write(status):
        tabs = [("readiness", "Pilot readiness and reports", readiness), ("training", "Training focus", training), ("status", "Readback servers", status), ("switch", "Switch ATC region", SWITCH_HTML)]
        body = "<h1>Command</h1><div class='sub'>Command only &middot; pilots do not see this page or its link</div><nav class='tabs'>%s</nav>%s<script>%s</script>" % (
            "".join("<a href='#%s'>%s</a>" % (k, esc(t)) for k, t, _ in tabs), "".join("<section id='%s'>%s</section>" % (k, b) for k, _, b in tabs), SWITCH_JS)
        open(os.path.join(out, "command.html"), "w", encoding="utf-8").write(shell("Command - VMFA-225 Pilot Records", "<a href='index.html'>Greenie board</a> &rsaquo; Command", body, ""))
        if os.path.exists(os.path.join(out, "status.html")):
            os.remove(os.path.join(out, "status.html"))   # the first version's page
    try:
        fleet = _get("/api/fleet")
    except Exception as e:  # the launcher is down: say so, plainly
        return write("<div class='panel' style='border-color:#f85149'><b style='color:#f85149'>The Readback launcher on the dev box did not answer.</b><div class='m'>%s</div></div>" % esc(str(e)[:200]))
    try:
        el = _get("/api/elevenlabs-fleet")
    except Exception:
        el = None
    fleet = [r for r in fleet if not r.get("self")]   # the dev box itself runs no ATC (operator 2026-12-17: "remove host box")
    known = [(cs, label.split("|")[-1].strip().lower()) for cs, label, _, _ in gp.roster()]
    cards, up, running, flying_all, alerts_all = [], 0, 0, [], 0
    for r in fleet:
        h, v, air, mis = r.get("health") or {}, r.get("version") or {}, r.get("air") or {}, r.get("mission") or {}
        roles = r.get("running") or []
        running += len(roles)
        online = bool(r.get("hostUp") and r.get("launcherUp"))
        up += online
        state, col = ("Online", "#3fb950") if online else ("Launcher down", "#e8b400") if r.get("hostUp") else ("Offline", "#f85149")
        gci = h.get("gci")
        idle = None if not roles else False   # a rig running no ATC needs no SRS or Tacview: grey, not red
        dots = [dot(True if h.get("srs") else idle, "SRS"), dot(True if h.get("tacview") else idle, "Tacview"), dot(bool(h.get("openai")), "OpenAI"),
                dot(None if gci in (None, "absent") else gci == "online" and not h.get("gciOffStation"), "GCI",
                    "not installed" if gci in (None, "absent") else "off station" if h.get("gciOffStation") else h.get("gciRadars") or gci)]
        by = collections.defaultdict(list)
        for x in roles:
            by[x.get("region") or "-"].append(re.sub(r"^vSFG-7 | \([^)]*\)$", "", x.get("name") or "?"))
        rolehtml = "".join("<div class='rg'><b>%s</b> <span class='mu'>%d roles</span><div>%s</div></div>" % (
            esc(k.capitalize()), len(vs), " ".join("<span class='chip'>%s</span>" % esc(n) for n in sorted(vs))) for k, vs in sorted(by.items())) or "<div class='mu'>No ATC roles running.</div>"
        contacts = air.get("contacts") or []
        flying = sorted({c.get("callsign") or "" for c in contacts if any(cs in (c.get("callsign") or "").lower() or (nm and nm in (c.get("callsign") or "").lower()) for cs, nm in known)})
        flying_all += flying
        al = collections.Counter((a.get("level") or "warn", re.sub(r"\s+in\s*$", "", re.sub(r"\d+s\b", "", a.get("message") or "").strip())) for a in r.get("alerts") or [])
        alerts_all += len(al)
        alhtml = "".join("<div class='al %s'>%s%s</div>" % (lv, esc(msg), "") for (lv, msg), n in sorted(al.items())[:6])
        cards.append("""<div class="panel rig" style="border-top:4px solid %s"><div class="rh"><b>%s</b><span style="color:%s">%s</span></div>
<div class="sts">%s</div>
<table class="kv"><tr><td>Mission</td><td>%s</td></tr><tr><td>Theatre</td><td>%s</td></tr><tr><td>Build</td><td>%s</td></tr>
<tr><td>In the air</td><td>%s</td></tr><tr><td>Squadron pilots</td><td>%s</td></tr></table>
<div class="cap">ATC running (%d)</div>%s%s</div>""" % (
            col, esc(r.get("label") or r.get("name") or "?"), col, state, "".join(dots),
            esc(re.sub(r"\.miz$", "", mis.get("name") or "")) or "<span class='mu'>none loaded</span>", esc(mis.get("theatre") or "-"),
            ("%s%s <span class='mu'>built %s</span>" % (esc(v.get("short") or "?"), " (local changes)" if v.get("modified") else "", esc((v.get("time") or "")[:10]))) if v else "<span class='mu'>unknown</span>",
            ("%d aircraft (%d blue, %d red), %d on the ground" % (air.get("airborne", 0), air.get("blue", 0), air.get("red", 0), air.get("onGround", 0))) if air.get("connected") else "<span class='mu'>Tacview not connected</span>",
            esc(", ".join(flying)) or "<span class='mu'>none</span>", len(roles), rolehtml,
            ("<div class='cap'>Alerts, past 5 minutes</div>" + alhtml) if alhtml else ""))
    vers = {(r.get("version") or {}).get("short") for r in fleet if (r.get("running") or [])}
    tiles = [("%d of %d" % (up, len(fleet)), "Rigs online"), (running, "ATC roles running"), (len(flying_all), "Squadron pilots flying"),
             (alerts_all, "Active alerts"), ("Same" if len(vers) <= 1 else "Mixed", "Build across the rigs")]
    elhtml = ""
    if el:
        pct = el.get("percent") or 0
        lvl = {"ok": "#3fb950", "warn": "#e8b400"}.get(el.get("level"), "#f85149")
        elhtml = """<h2>ElevenLabs voice credits</h2><div class="panel"><div class="rh"><b>%s of %s used (%.0f%%)</b><span style="color:%s">%s</span></div>
<div class="bar"><div style="width:%d%%;background:%s"></div></div><div class="m">Resets %s. Projected at this rate: %s by the reset. By rig this period: %s.</div></div>""" % (
            format(el.get("credits", 0), ","), format(el.get("quota", 0), ","), pct, lvl, esc((el.get("level") or "").upper()), min(100, round(pct)), lvl,
            esc((el.get("periodEnd") or "")[:10]), format(el.get("projected", 0), ","),
            esc(", ".join("%s %s" % (x.get("label"), format(x.get("credits", 0), ",")) for x in el.get("rigs") or [] if x.get("credits"))) or "none")
    write("""<div class="sub" style="margin-top:0">Read-only copy of the Readback fleet page &middot; checked every 15 minutes, uploaded again only when something has changed</div>
<div class="tiles">%s</div><div class="rigs">%s</div>%s
<p class="m">Squadron pilots are aircraft whose callsign matches the roster. Updates and single roles are done on the Readback dashboard on the LAN.</p>""" % (
        "".join('<div class="tile"><b>%s</b><span>%s</span></div>' % (v, esc(k)) for v, k in tiles), "".join(cards), elhtml))


def build_index(ctx, built, out):
    names = {cs: label for cs, label, _, _ in gp.roster()}
    rows = []
    for cs, plist in ctx["grp"].items():
        st = ps.stats(plist)
        rows.append((st["avg"] or 0, "<tr><td class='n'>%s</td><td class='a'>%s</td><td class='a'>%d</td><td>%s</td></tr>" % (
            ("<a href='pilots/%s.html'>%s</a>" % (slug(cs), esc(names.get(cs, cs)))) if cs in built else esc(names.get(cs, cs)),
            "%.2f" % st["avg"] if st["avg"] is not None else "-", st["n"], "".join(plink(p, cs, "") for p in reversed(plist[-15:])))))
    legend = "".join('<span class="sq" style="background:%s"></span> %s &nbsp; ' % (gp.COLOURS[k][0], esc(gp.COLOURS[k][2])) for k in ("_OK_", "OK", "(OK)", "---", "C", "B", "WO", "WOFD"))
    body = """<h1>Greenie board</h1><div class="sub">Newest pass on the left, the last 15 for each pilot. Click a square for that pass's card and profile (squares from the old board have none). A name in blue has a pilot page. <a href="squadron.html">Squadron reports</a> has trends, common faults, sessions and leaderboards.</div>
<div class="tw" style="margin-top:12px"><table class="board"><tr><th>Pilot</th><th>Average</th><th>Passes</th><th>Passes, newest first</th></tr>%s</table></div>
<div class="leg">%s a number is the wire; a circle is Case III</div>""" % ("".join(r for _, r in sorted(rows, key=lambda x: -x[0])), legend)
    open(os.path.join(out, "index.html"), "w", encoding="utf-8").write(shell("VMFA-225 Pilot Records", "Squadron", body, "", script=False))


def main():
    args = [a for a in sys.argv[1:] if not a.startswith("--")]
    opt = lambda k, d: sys.argv[sys.argv.index(k) + 1] if k in sys.argv else d
    days, out = int(opt("--days", 30)), opt("--out", OUT)
    args = [a for a in args if a not in (str(days), out)]
    if not args:
        print(__doc__)
        return 2
    os.makedirs(os.path.join(out, "pilots"), exist_ok=True)
    shutil.copyfile(os.path.join(os.path.dirname(HERE), "vsfg7_patch.png"), os.path.join(out, "patch.png"))
    now = dt.datetime.now().astimezone()
    everyone = gp.load_passes(now.date())
    grp, _ = ps.grouped(everyone)
    first = min((p["t"] for p in everyone if not p.get("manual")), default=now)
    events = mr.read_events((now - first).days + 2)
    ctx = {"now": now, "everyone": everyone, "grp": grp, "events": events, "recs": mr.link_passes(mr.approaches(events), everyone)}
    if [a.lower() for a in args] == ["all"]:   # every pilot with a pass on record
        args = sorted(grp)
    built = {cs for cs in (build_pilot(a, ctx, days, "--force" in sys.argv, out) for a in args) if cs}
    build_index(ctx, built, out)
    build_command(out, build_squadron(ctx, built, out, days), training_rollup(ctx, built))
    print(os.path.join(out, "index.html"))
    return 0


if __name__ == "__main__":
    sys.exit(main())
