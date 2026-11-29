# -*- coding: utf-8 -*-
"""Case I Paddles (LSO) call sequence - one F/A-18C kneeboard page, Day + Night, + PDF (Pillow).

The pilot's Case I calls to Readback ATC's Paddles on 128.300 and what comes back:
3 mile initial, break, abeam, then the groove call, ball call, Paddles' corrections,
red / green deck. Same look and page size (1289 x 2190) as the Case III Comms cards:
the drawing code is docs/case3-flow/build_case3_flow.py, imported.

Replies are the code's wording on the build in BUILD: cmd/atc/lso.go (initial, break,
abeam, ball, Clara, green deck) and pkg/lso/lso.go (the groove calls and when they fire).

Made 2026-11-29 (operator: "make a FA18 kneeboard for the LSO call sequence", after
Paddles' groove call came on Wilbur's 3 mile initial - fixed in aa8a497).

Run:  python -I -X utf8 docs/paddles-flow/build_paddles_kneeboard.py      (from the repo root)
"""
import importlib.util
import os
import shutil

from reportlab.pdfgen import canvas

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
_spec = importlib.util.spec_from_file_location("c3", os.path.join(REPO, "docs", "case3-flow", "build_case3_flow.py"))
C3 = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(C3)
P, W, H, M = C3.P, C3.W, C3.H, C3.M

BUILD = "Readback ATC main aa8a497, 29 NOV 2026"
C3.BUILD = BUILD
OUTS = {"day": ("Paddles_Case_I_Calls.png", "Paddles Case I Calls.pdf"),
        "night": ("Paddles_Case_I_Calls_Night.png", "Paddles Case I Calls (Night).pdf")}
DESKTOP = [r"C:\Users\afhin\OneDrive\Desktop\SKYEYE ATC Dev\Documentation"]


class KPage(C3.Page):
    """The Case III page with a Case I Paddles header."""

    def __init__(self, title, gap=0):
        self.gap = gap
        self.im = C3.Image.new("RGB", (W, H), P["bg"])
        self.d = C3.ImageDraw.Draw(self.im)
        d = self.d
        d.rectangle((0, 0, W, 150), fill=P["dark"])
        lg, mk = C3.logo(122)
        self.im.paste(lg, (30, 14), mk)
        d.ellipse((29, 13, 152, 136), outline=P["ring"], width=3)
        d.text((178, 30), "vSFG-7  ·  READBACK ATC  ·  CASE I  ·  PADDLES" + P.get("kick", ""), font=C3.F_KICK, fill=P["yellow"])
        d.text((176, 62), title, font=C3.F_TITLE, fill=P["title"])
        d.rectangle((0, 150, W, 158), fill=P["yellow"])
        d.polygon([(0, 172), (430, 172), (400, 232), (0, 232)], fill=P["dark"])
        d.text((22, 182), "PILOT CALLS", font=C3.F_TAB, fill=P["white"])
        bx = W - M - 300
        d.polygon([(bx, 186), (bx + 160, 186), (bx + 150, 222), (bx - 10, 222)], fill=P["chip"])
        d.text((bx + 14, 188), "F/A-18C", font=C3.bahn(30, "Bold"), fill=P["white"])
        d.text((bx + 172, 188), "Readback", font=C3.bahn(30, "SemiBold"), fill=P["grey"])
        d.text((M - 14, 246), "Day VMC overhead.  Say your modex first on every call.  Examples use Raider 302.",
               font=C3.F_INTRO, fill=P["ink"])
        d.line((0, 290, W, 290), fill=P["ink"], width=3)
        self.y = 306


def page(gap=0):
    p = KPage("Case I: Initial to Trap", gap)
    p.radios([
        ("PADDLES (LSO)", "128.300 AM", "COMM 2  ·  from the initial", P["blue"]),
        ("MARSHAL", "306.300 AM", "COMM 1  CH 3", P["teal"]),
        ("DECKBOSS", "128.600 AM", "after green deck", P["chip"]),
    ])
    p.step("1", P["teal"], "3 MILES ASTERN, 800 ft ON BRC: INITIAL", [
        ("SAY", "302, three mile initial"),
        ("HEAR", "302, Paddles, roger, call the break."),
    ], [("No ball call yet.", "The groove call comes after your break and downwind.")])
    p.step("2", P["teal"], "OVER THE SHIP: THE BREAK", [
        ("SAY", "302, in the break"),
        ("HEAR", "302, Paddles, roger, call abeam."),
    ], [("Level break to port at 800 ft,", "descend to 600 ft downwind, 1 - 1.5 nm abeam.")])
    p.step("3", P["orange"], "ABEAM THE LSO PLATFORM: THE 180", [
        ("SAY", "302 abeam"),
        ("HEAR", "302, Paddles contact, you've got 22 knots down the angle, 4 from starboard."),
    ], [("Wind over the deck,", "down the angled deck. On speed, 600 ft. The 90 at 450 - 500 ft, the 45 at 370 - 400.")])
    p.step("4", P["purple"], "1 nm, WINGS LEVEL: THE GROOVE CALL", [
        ("HEAR", "Hornet in the groove, three-quarters of a mile, call the ball."),
        ("SAY", "302, Hornet ball, 5.5"),
        ("HEAR", "Roger ball."),
        ("OR SAY", "302, Clara, 5.0      (no ball)"),
        ("HEAR", "Paddles contact, keep it coming."),
    ], [("Modex, type, fuel state.", "Called the ball early? Paddles takes it and does not ask again.")])
    p.step("5", P["blue"], "STOPPED IN THE WIRES: RED DECK, GREEN DECK", [
        ("SAY", "302, red deck"),
        ("HEAR", "Nothing - the deck is foul, the next jet is waved off at 1/4 nm."),
        ("SAY", "302, green deck      (clear of the landing area)"),
        ("HEAR", "302, Paddles, roger green deck, contact Deckboss, one two eight point six."),
    ], last=True)
    p.panel("IN THE GROOVE  ·  FLY HIS CALLS, NO READBACK", [
        [("High:  ", "b"), ("A little high.", "s"), ("  ·  ", "n"), ("You're high.", "s"), ("  ·  ", "n"),
         ("You're high, bring it down.", "s")],
        [("Low:  ", "b"), ("A little low.", "s"), ("  ·  ", "n"), ("You're low, power.", "s"), ("  ·  ", "n"),
         ("Power!", "s"), ("  ·  ", "n"), ("POWER!", "s"), ("  ·  ", "n"), ("Power, power, POWER!", "s")],
        [("Lineup:  ", "b"), ("Right for lineup.", "s"), ("  ·  ", "n"), ("Come left.", "s"), ("  ·  ", "n"),
         ("You're lined up left / right.", "s")],
        [("AoA:  ", "b"), ("You're fast.", "s"), ("  ·  ", "n"), ("You're slow.", "s"), ("    Over-correcting:  ", "n"),
         ("Easy with it.", "s")],
        [("After your ball call he calls every second while you are off, until the ramp.", "g")],
        [("Wave off, wave off, wave off.", "s"), ("  Mandatory: power, climb straight ahead, back to the pattern.", "n")],
        [("302, foul deck, wave off, wave off, proceed to bolter pattern.", "s"), ("  Deck not clear at 1/4 nm.", "n")],
        [("Bolter, bolter, bolter.", "s"), ("  Power, fly off, downwind, call abeam again.", "n")],
    ])
    p.footer("vSFG-7  Paddles Case I")
    return p


def fit():
    slack = (H - 70 - 24) - page(0).panel_bottom
    if slack < 0:
        raise SystemExit("page overflows by %d px - trim it" % -slack)
    return page(slack / 4).im


def build(theme):
    P.clear()
    P.update(C3.DAY if theme == "day" else dict(C3.NIGHT, kick="  ·  NIGHT"))
    png, pdf = OUTS[theme]
    fit().save(os.path.join(HERE, png), optimize=True)
    pw, ph = W * 72 / 200, H * 72 / 200
    c = canvas.Canvas(os.path.join(HERE, pdf), pagesize=(pw, ph))
    c.setTitle("Paddles Case I Calls" + (" (Night)" if theme == "night" else ""))
    c.drawImage(os.path.join(HERE, png), 0, 0, pw, ph)
    c.showPage()
    c.save()
    for dst in DESKTOP:
        if os.path.isdir(dst):
            for name in (png, pdf):
                shutil.copy2(os.path.join(HERE, name), os.path.join(dst, name))
    print("wrote", png, pdf)


def main():
    for theme in OUTS:
        build(theme)


if __name__ == "__main__":
    main()
