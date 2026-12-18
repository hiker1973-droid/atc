# -*- coding: utf-8 -*-
"""Rebuild the pilot records site and upload it to Cloudflare Pages, with no window (the nightly task runs this
under pythonw; operator 2026-12-17 "add the nightly upload"). Same two steps as publish.cmd. A log of each run is
kept in Reports\\_data\\pilot-site-publish.log; if the build fails, nothing is uploaded and yesterday's copy stays online.
"""
import datetime as dt
import glob
import hashlib
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
SITE = r"C:\Users\afhin\OneDrive\Desktop\SKYEYE ATC Dev\Pilot Site Preview"
LOG = r"C:\Users\afhin\OneDrive\Desktop\SKYEYE ATC Dev\Reports\_data\pilot-site-publish.log"
PROJECT = "vmfa225-pilots"
STAMP = os.path.join(os.path.dirname(LOG), "pilot-site-published.txt")   # fingerprint of what is online
PYTHON = os.path.join(os.path.dirname(sys.executable), "python.exe")


def run(log, args, shell=False):
    log.write("> %s\n" % (args if shell else " ".join(args)))
    log.flush()
    p = subprocess.run(args, cwd=HERE, shell=shell, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                       creationflags=subprocess.CREATE_NO_WINDOW, env=dict(os.environ, WRANGLER_HIDE_BANNER="true", CI="1"), timeout=1800)
    text = p.stdout.decode("utf-8", "replace")
    log.write("\n".join(text.splitlines()[-12:]) + "\nexit %d\n" % p.returncode)
    log.flush()
    return p.returncode


def fingerprint():
    """Hash of every file in the built site, ignoring the "Built <time>" footer, so a rebuild with no new data
    (the task runs every 15 minutes, operator 2026-12-17) uploads nothing."""
    h = hashlib.sha256()
    for root, dirs, files in os.walk(SITE):
        dirs.sort()
        for name in sorted(files):
            path = os.path.join(root, name)
            data = open(path, "rb").read()
            if name.endswith(".html"):
                data = re.sub(rb"<footer>Built [^<]*?from", b"<footer>from", data)
            h.update(os.path.relpath(path, SITE).encode() + b"\0" + hashlib.sha256(data).digest())
    for path in sorted(glob.glob(os.path.join(HERE, "functions", "*.js")) + [os.path.join(HERE, "wrangler.toml")]):
        h.update(os.path.basename(path).encode() + b"\0" + hashlib.sha256(open(path, "rb").read()).digest())   # the sign-in service too
    return h.hexdigest()


def main():
    old = open(LOG, encoding="utf-8", errors="replace").read()[-40000:] if os.path.exists(LOG) else ""
    with open(LOG, "w", encoding="utf-8") as log:
        log.write(old + "\n==== %s\n" % dt.datetime.now().strftime("%Y-%m-%d %H:%M"))
        if run(log, [PYTHON, "-I", "-B", os.path.join(os.path.dirname(HERE), "site_build.py"), "all"]):
            log.write("BUILD FAILED: not uploaded\n")
            return 1
        mark = fingerprint()
        if os.path.exists(STAMP) and open(STAMP).read().strip() == mark:
            log.write("no change: not uploaded\n")
            return 0
        if run(log, 'npx wrangler pages deploy "%s" --project-name %s --branch main --commit-dirty=true' % (SITE, PROJECT), shell=True):
            log.write("UPLOAD FAILED\n")
            return 1
        open(STAMP, "w").write(mark)
        log.write("published\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
