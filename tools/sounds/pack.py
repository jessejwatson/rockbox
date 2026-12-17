#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-or-later
"""The nature pack (SFS-T03): fetch the chosen Freesound recordings, check
their licences, and build the loops, the manifest and the credits.

  pack.py fetch            download each source in pack.json to the cache,
                           checking its licence on Freesound (CC0 or CC-BY
                           only), and record its URL, author, licence and
                           SHA-256 in sources.lock.json
  pack.py build OUT/       make each loop from the cached sources (which
                           must match sources.lock.json's SHA-256s), and
                           write OUT/manifest.json and OUT/credits.txt
  pack.py search QUERY     list Freesound sounds for QUERY with an allowed
                           licence, longest first, to choose from

Every request to Freesound is counted in .requests, at most BUDGET in any
24 hours, and a 429 from it ends the run.

The API needs FREESOUND_API_KEY; the original files need an OAuth2 token,
FREESOUND_OAUTH_TOKEN (without it, the high-quality previews are used,
and the lock says so). Freesound requires PKCE (S256) to get one: the
steps are in docs/quaver/DESIGN.md, "The nature pack". Building needs only the cache: the sources are
pinned by their SHA-256, so a build is reproducible.
"""
import argparse
import concurrent.futures
import fcntl
import hashlib
import http.client
import json
import os
import shutil
import sys
import threading
import time
import urllib.parse
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
API = "https://freesound.org/apiv2"
CACHE = os.environ.get("QUAVER_SOUNDS_CACHE", os.path.join(HERE, ".cache"))
PACK = os.path.join(HERE, "pack.json")
LOCK = os.path.join(HERE, "sources.lock.json")
NATURE = os.path.join(HERE, "..", "..", "companion", "internal", "sounds", "nature.json")

# The licences a source may have: CC0, or CC-BY (any version). Not
# CC-BY-NC, not Sampling+.
LICENCES = {
    "publicdomain/zero/1.0": "CC0 1.0",
    "licenses/by/3.0": "CC BY 3.0",
    "licenses/by/4.0": "CC BY 4.0",
}


def licence(url):
    """The licence's name if a source may have it, else None."""
    u = urllib.parse.urlparse(url)
    if u.hostname not in ("creativecommons.org", "www.creativecommons.org"):
        return None
    return LICENCES.get(u.path.strip("/"))


# ---- requests, and their budget ----

# Freesound allows a user 500 requests a day with downloads (each range is
# one, and the API's lookups count too), over the last 24 hours, not from
# midnight; and 30 a minute. We stay far below.
BUDGET = 150  # requests in any 24 hours
DAY = 24 * 60 * 60
PER_MINUTE = 20
REQUESTS = os.path.join(HERE, ".requests")  # when each was sent; not in the cache, so clearing that keeps the count


class Stopped(Exception):
    """No more requests in this run."""


class Throttled(Stopped):
    """Freesound's request limit (429): asking again only waits longer."""


class OverBudget(Stopped):
    """Our own limit."""


class Budget(urllib.request.BaseHandler):
    """Counts every request in a file before it's sent (a redirect's and a
    retry's too, whether it succeeds or not), and refuses the ones past BUDGET
    in 24 hours. After a 429 nothing more is sent."""

    handler_order = 1  # before the request is sent

    def __init__(self, path=None):
        self.path = path or REQUESTS
        self.stop = threading.Event()

    def sent(self, now=None):
        """When each request of the last 24 hours was sent. A line that can't
        be read is an error: a count that may be too low is no budget."""
        now = time.time() if now is None else now
        if not os.path.exists(self.path):
            return []
        with open(self.path) as f:
            at = [float(line.split()[0]) for line in f if line.strip()]
        return [t for t in at if t > now - DAY]

    def http_request(self, req):
        while True:
            if self.stop.is_set():
                raise Throttled("Freesound's limit was reached")
            with open(self.path + ".lock", "w") as lock:
                fcntl.flock(lock, fcntl.LOCK_EX)  # other threads and other runs
                now = time.time()
                at = self.sent(now)
                if len(at) >= BUDGET:
                    more = time.strftime("%d %b %H:%M", time.localtime(sorted(at)[len(at) - BUDGET] + DAY))
                    raise OverBudget(f"{len(at)} requests to Freesound in the last 24 hours, of {BUDGET}: the next can go at {more}")
                minute = [t for t in at if t > now - 60]
                if len(minute) < PER_MINUTE:
                    with open(self.path, "a") as f:
                        u = urllib.parse.urlparse(req.full_url)  # no query: nothing secret
                        f.write(f"{now:.3f} {u.hostname}{u.path} {req.get_header('Range', '')}\n")
                        f.flush()
                        os.fsync(f.fileno())
                    return req
                wait = min(minute) + 60 - now
            time.sleep(max(0.1, wait))

    https_request = http_request

    def http_error_429(self, req, fp, code, msg, hdrs):
        self.stop.set()
        raise Throttled(f"{req.full_url}: {fp.read(500).decode(errors='replace')}")


budget = Budget()
opener = urllib.request.build_opener(budget)


def get(path, params=None, oauth=False, raw=False):
    params = dict(params or {})
    headers = {"User-Agent": "quaver-sounds-pack"}
    if oauth:
        headers["Authorization"] = "Bearer " + os.environ["FREESOUND_OAUTH_TOKEN"]
    else:
        # a header, so the key is in no URL or log
        headers["Authorization"] = "Token " + os.environ["FREESOUND_API_KEY"]
    url = path if path.startswith("http") else API + path
    if params:
        url += ("&" if "?" in url else "?") + urllib.parse.urlencode(params)
    req = urllib.request.Request(url, headers=headers)
    with opener.open(req, timeout=120) as r:
        body = r.read()
    return body if raw else json.loads(body)


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def md5(path):
    """What Freesound gives to check a file by."""
    with open(path, "rb") as f:
        return hashlib.file_digest(f, "md5").hexdigest()


def load(path, default):
    if not os.path.exists(path):
        return default
    with open(path) as f:
        return json.load(f)


def save(path, v):
    with open(path + ".tmp", "w") as f:
        json.dump(v, f, indent=1, sort_keys=True)
        f.write("\n")
    os.replace(path + ".tmp", path)


PARTS = 8  # connections a download: Freesound sends each about 75 KB/s or more
TRIES = 3  # a piece's requests: each is one of the budget's


class NoRanges(Exception):
    """The server sends the whole file only."""


def missing(parts, size):
    """The [from, to) ranges of a file of size that aren't in parts, whose
    files are named by where they start."""
    out, at = [], 0
    for name in sorted(os.listdir(parts)):
        if not name.isdigit():
            continue
        a = int(name)
        if a > at:
            out.append((at, a))
        at = max(at, a + os.path.getsize(os.path.join(parts, name)))
    if at < size:
        out.append((at, size))
    return out


def pieces(ranges, n=PARTS):
    """ranges, cut into about n pieces of much the same length."""
    each = max(1 << 20, -(-sum(b - a for a, b in ranges) // n))
    return [(s, min(s + each, b)) for a, b in ranges for s in range(a, b, each)]


def download(url, path, oauth=False):
    """url to path, in pieces over PARTS connections. What arrived is kept,
    so an interrupted download goes on where it stopped."""
    head = {"User-Agent": "quaver-sounds-pack"}
    if oauth:
        head["Authorization"] = "Bearer " + os.environ["FREESOUND_OAUTH_TOKEN"]

    def ask(a, b):  # [a, b)
        req = urllib.request.Request(url, headers=head | {"Range": f"bytes={a}-{b - 1}"})
        r = opener.open(req, timeout=120)
        if r.status != 206:
            r.close()
            raise NoRanges(url)
        return r

    try:
        with ask(0, 1) as r:
            size = int(r.headers["Content-Range"].rpartition("/")[2])
    except NoRanges:  # one connection, from the start
        req = urllib.request.Request(url, headers=head)
        with opener.open(req, timeout=120) as r, open(path + ".tmp", "wb") as f:
            shutil.copyfileobj(r, f, 1 << 20)
            want = r.headers["Content-Length"]
        if want and os.path.getsize(path + ".tmp") != int(want):
            raise OSError(f"{url}: cut short")
        os.replace(path + ".tmp", path)
        return
    parts = path + f".{size}.parts"
    os.makedirs(parts, exist_ok=True)

    def piece(p):
        a, b = p
        for attempt in range(TRIES):
            try:
                with ask(a, b) as r, open(os.path.join(parts, f"{a:012d}"), "wb") as f:
                    while a < b:
                        if budget.stop.is_set():  # a 429 for another piece
                            raise Throttled("Freesound's limit was reached")
                        body = r.read(min(1 << 18, b - a))
                        if not body:
                            raise OSError(f"{url}: cut short")
                        f.write(body)
                        a += len(body)
                return
            except (OSError, http.client.HTTPException) as e:
                if attempt == TRIES - 1 or getattr(e, "code", 0) in (401, 403, 404):
                    raise
                time.sleep(2 ** attempt)  # then on from what arrived

    with concurrent.futures.ThreadPoolExecutor(PARTS) as pool:
        list(pool.map(piece, pieces(missing(parts, size))))
    if missing(parts, size):
        raise OSError(f"{url}: not all of it arrived")
    with open(path + ".tmp", "wb") as f:
        for name in sorted(os.listdir(parts)):
            if name.isdigit():
                f.seek(int(name))
                with open(os.path.join(parts, name), "rb") as g:
                    shutil.copyfileobj(g, f, 1 << 20)
    if os.path.getsize(path + ".tmp") != size:
        raise OSError(f"{url}: {os.path.getsize(path + '.tmp')} bytes, not {size}")
    os.replace(path + ".tmp", path)
    shutil.rmtree(parts)


def fields():
    return "id,name,username,license,url,type,duration,samplerate,channels,previews,md5"


def fetch(args):
    pack = load(PACK, None)
    lock = load(LOCK, {})
    os.makedirs(CACHE, exist_ok=True)
    original = bool(os.environ.get("FREESOUND_OAUTH_TOKEN"))
    bad = []
    sounds = pack["sounds"] + (pack.get("alternates", []) if args.alternates else [])
    for snd in [s for s in sounds if not args.only or s["id"] in args.only]:
        for src in snd["sources"]:
            sid = str(src["id"])
            old = lock.get(sid)
            if not args.update and old and old["kind"] == "original":
                path = os.path.join(CACHE, old["file"])
                if os.path.exists(path) and sha256(path) == old["sha256"]:
                    print(f"{snd['id']}: {old['name']} is here already", flush=True)
                    continue  # its licence was checked when it was fetched
            meta = get(f"/sounds/{sid}/", {"fields": fields()})
            lic = licence(meta["license"])
            if lic is None:
                bad.append(f"{snd['id']}: {meta['url']} is {meta['license']}: not CC0 or CC-BY")
                continue
            kind = "original" if original else "preview-hq-ogg"
            path = os.path.join(CACHE, f"{sid}.{meta['type']}" if original else f"{sid}.preview.ogg")
            if not (old and os.path.exists(path) and sha256(path) == old["sha256"]):
                download(API + f"/sounds/{sid}/download/" if original else meta["previews"]["preview-hq-ogg"],
                         path, oauth=original)
            if original and md5(path) != meta["md5"]:
                bad.append(f"{snd['id']}: {path} isn't Freesound's file (its MD5 is {meta['md5']})")
                continue
            digest = sha256(path)
            if old and old["kind"] == kind and old["sha256"] != digest and not args.update:
                bad.append(f"{snd['id']}: {meta['url']} changed (SHA-256 {digest}, locked {old['sha256']}); --update takes it")
                continue
            lock[sid] = {
                "url": meta["url"], "name": meta["name"], "author": meta["username"],
                "licence": lic, "licence_url": meta["license"], "file": os.path.basename(path),
                "kind": kind, "sha256": digest, "duration_s": meta["duration"],
                "samplerate": meta.get("samplerate"), "channels": meta.get("channels"),
            }
            save(LOCK, lock)  # after each, so a stopped fetch keeps what it has
            print(f"{snd['id']}: {meta['name']} by {meta['username']} ({lic}, {kind}) {digest[:12]}", flush=True)
    for b in bad:
        print("ERROR", b, file=sys.stderr)
    return 1 if bad else 0


def search(args):
    allowed = " OR ".join(f'license:"{n}"' for n in ("Creative Commons 0", "Attribution"))
    r = get("/search/", {
        "query": args.query, "filter": f"({allowed}) duration:[{args.min_seconds} TO *]",
        "fields": "id,name,username,license,duration,samplerate,type,num_downloads,avg_rating,url",
        "sort": "rating_desc", "page_size": args.n,
    })
    for s in r["results"]:
        lic = licence(s["license"]) or s["license"]
        print(f'{s["id"]:>8} {s["duration"]:7.0f}s {s.get("samplerate") or 0:>6} {s["type"]:5} '
              f'{lic:10} r{s.get("avg_rating") or 0:.1f} {s["name"]} by {s["username"]}')
    return 0


def spent(args):
    at = budget.sent()
    print(f"{len(at)} of {BUDGET} requests to Freesound in the last 24 hours")
    return 0


def build(args):
    import loops  # numpy, scipy: only for building
    pack = load(PACK, None)
    lock = load(LOCK, {})
    os.makedirs(args.out, exist_ok=True)
    manifest = {"pack": pack["pack"], "release": pack["release"], "format": pack["format"],
                "lufs": pack["lufs"], "sounds": []}
    credits = []
    sounds = pack["sounds"]
    if args.only:  # an alternate can be built too, to compare
        sounds = [s for s in sounds + pack.get("alternates", []) if s["id"] in args.only]
    for snd in sounds:
        pieces, sources, skip, at = [], [], [], 0.0
        for src in snd["sources"]:
            sid = str(src["id"])
            entry = lock.get(sid)
            if entry is None:
                sys.exit(f"{snd['id']}: source {sid} isn't fetched (pack.py fetch)")
            if entry["kind"] != "original" and not args.previews:
                sys.exit(f"{snd['id']}: only the preview of source {sid} is here: fetch the original, or build with --previews to try it")
            path = os.path.join(CACHE, entry["file"])
            if not os.path.exists(path) or sha256(path) != entry["sha256"]:
                sys.exit(f"{snd['id']}: {path} isn't the locked file (pack.py fetch)")
            x = loops.decode(path)
            s, e = src.get("from", 0), src.get("to")
            x = x[int(s * loops.RATE):int(e * loops.RATE) if e else None]
            pieces.append(x)
            skip += [(a - s + at, b - s + at) for a, b in src.get("skip", [])]
            at += len(x) / loops.RATE - loops.JOIN
            sources.append({k: entry[k] for k in ("url", "name", "author", "licence", "licence_url", "sha256", "kind")}
                           | {"from_s": s, "to_s": e})
            if entry["licence"].startswith("CC BY"):
                credits.append(f'"{entry["name"]}" by {entry["author"]} ({entry["url"]}), '
                               f'{entry["licence"]} ({entry["licence_url"]}): {snd["title"]}, '
                               f'cut, joined, looped, filtered and level-matched.')
        x = loops.join(pieces)
        loop, report = loops.process(x, snd.get("minutes", 10) * 60, pack["lufs"], skip=skip, even=snd.get("even", False), **snd.get("limits", {}))
        name = snd["file"]
        out = os.path.join(args.out, name)
        # the tags are what the player's Home card shows: "Light rain / Sounds"
        loops.encode(loop, out, pack["format"]["ffmpeg"].split(),
                     tags={"TITLE": snd["title"], "ARTIST": "Sounds"})
        manifest["sounds"].append({
            "id": snd["id"], "title": snd["title"], "file": name, "sha256": sha256(out),
            "size": os.path.getsize(out), "why": snd.get("why", ""), "sources": sources, "report": report,
        })
        print(f'{snd["id"]}: {report["loop_s"]:.0f} s, {report["lufs"]} LUFS, {report["true_peak_dbtp"]} dBTP, '
              f'{report["transients"]} transients and {report["spikes"]} spikes in the source (repeats {report["repeats"]}), '
              f'{report["events_left_in_loop"]} left; seam {report["seam_db"]} dB '
              f'(inside: median {report["inside_median_db"]}, p95 {report["inside_p95_db"]})')
    save(os.path.join(args.out, "manifest.json"), manifest)
    # the companion's built-in list (companion/internal/sounds/nature.json)
    nature = {"release": pack["release"], "sounds": [{
        "id": s["id"], "title": s["title"], "file": s["file"], "sha256": s["sha256"], "size": s["size"],
        # CC BY asks for the licence's address, and to say it was changed
        "credit": "; ".join(f'"{x["name"]}" by {x["author"]} ({x["url"]}), {x["licence"]}'
                            + (f' ({x["licence_url"]}), edited into a loop' if x["licence"].startswith("CC BY") else "")
                            for x in s["sources"]),
    } for s in manifest["sounds"]]}
    if not args.only and not args.previews:
        save(NATURE, nature)
    with open(os.path.join(args.out, "credits.txt"), "w") as f:
        f.write(f'{pack["title"]}: sounds from Freesound (freesound.org).\n'
                "CC0 sounds need no credit; we thank their authors anyway:\n")
        for snd in manifest["sounds"]:
            for s in snd["sources"]:
                if s["licence"].startswith("CC0"):
                    f.write(f'  "{s["name"]}" by {s["author"]} ({s["url"]})\n')
        f.write("\nCC BY sounds, credited as their licences ask:\n")
        for c in credits:
            f.write(f"  {c}\n")
    return 0


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    f = sub.add_parser("fetch")
    f.add_argument("--update", action="store_true", help="take a source whose file changed")
    f.add_argument("--alternates", action="store_true", help="the second choices too")
    f.add_argument("--only", nargs="*", metavar="ID", help="just these sounds")
    sub.add_parser("budget", help="how many requests Freesound had in the last 24 hours")
    s = sub.add_parser("search")
    s.add_argument("query")
    s.add_argument("--min-seconds", type=int, default=300)
    s.add_argument("-n", type=int, default=30)
    b = sub.add_parser("build")
    b.add_argument("out")
    b.add_argument("--only", nargs="*")
    b.add_argument("--previews", action="store_true", help="also from previews, to try a sound: not for a release")
    a = ap.parse_args()
    return {"fetch": fetch, "search": search, "build": build, "budget": spent}[a.cmd](a)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Stopped as e:
        sys.exit(f"ERROR stopped, and what arrived is kept, so fetch again later: {e}")
