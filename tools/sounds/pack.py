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

The API needs FREESOUND_API_KEY; the original files need an OAuth2 token,
FREESOUND_OAUTH_TOKEN (without it, the high-quality previews are used,
and the lock says so). Building needs only the cache: the sources are
pinned by their SHA-256, so a build is reproducible.
"""
import argparse
import hashlib
import json
import os
import sys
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


def get(path, params=None, oauth=False, raw=False):
    params = dict(params or {})
    headers = {"User-Agent": "quaver-sounds-pack"}
    if oauth:
        headers["Authorization"] = "Bearer " + os.environ["FREESOUND_OAUTH_TOKEN"]
    else:
        params["token"] = os.environ["FREESOUND_API_KEY"]
    url = path if path.startswith("http") else API + path
    if params:
        url += ("&" if "?" in url else "?") + urllib.parse.urlencode(params)
    req = urllib.request.Request(url, headers=headers)
    with urllib.request.urlopen(req, timeout=120) as r:
        body = r.read()
    return body if raw else json.loads(body)


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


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


def fields():
    return "id,name,username,license,url,type,duration,samplerate,channels,previews,tags"


def fetch(args):
    pack = load(PACK, None)
    lock = load(LOCK, {})
    os.makedirs(CACHE, exist_ok=True)
    original = bool(os.environ.get("FREESOUND_OAUTH_TOKEN"))
    bad = []
    for snd in pack["sounds"]:
        for src in snd["sources"]:
            sid = str(src["id"])
            meta = get(f"/sounds/{sid}/", {"fields": fields()})
            lic = licence(meta["license"])
            if lic is None:
                bad.append(f"{snd['id']}: {meta['url']} is {meta['license']}: not CC0 or CC-BY")
                continue
            if original:
                ext = meta["type"]
                data = get(f"/sounds/{sid}/download/", oauth=True, raw=True)
                kind = "original"
            else:
                ext = "ogg"
                data = get(meta["previews"]["preview-hq-ogg"], {}, raw=True)
                kind = "preview-hq-ogg"
            path = os.path.join(CACHE, f"{sid}.{ext}")
            with open(path, "wb") as f:
                f.write(data)
            digest = sha256(path)
            old = lock.get(sid)
            if old and old["sha256"] != digest and not args.update:
                bad.append(f"{snd['id']}: {meta['url']} changed (SHA-256 {digest}, locked {old['sha256']}); --update takes it")
                continue
            lock[sid] = {
                "url": meta["url"], "name": meta["name"], "author": meta["username"],
                "licence": lic, "licence_url": meta["license"], "file": os.path.basename(path),
                "kind": kind, "sha256": digest, "duration_s": meta["duration"],
                "samplerate": meta.get("samplerate"), "channels": meta.get("channels"),
            }
            print(f"{snd['id']}: {meta['name']} by {meta['username']} ({lic}, {kind}) {digest[:12]}")
    save(LOCK, lock)
    for b in bad:
        print("ERROR", b, file=sys.stderr)
    return 1 if bad else 0


def search(args):
    allowed = " OR ".join(f'license:"{n}"' for n in ("Creative Commons 0", "Attribution"))
    r = get("/search/text/", {
        "query": args.query, "filter": f"({allowed}) duration:[{args.min_seconds} TO *]",
        "fields": "id,name,username,license,duration,samplerate,type,num_downloads,avg_rating,url",
        "sort": "rating_desc", "page_size": args.n,
    })
    for s in r["results"]:
        lic = licence(s["license"]) or s["license"]
        print(f'{s["id"]:>8} {s["duration"]:7.0f}s {s.get("samplerate") or 0:>6} {s["type"]:5} '
              f'{lic:10} r{s.get("avg_rating") or 0:.1f} {s["name"]} by {s["username"]}')
    return 0


def build(args):
    import loops  # numpy, scipy: only for building
    pack = load(PACK, None)
    lock = load(LOCK, {})
    os.makedirs(args.out, exist_ok=True)
    manifest = {"pack": pack["pack"], "release": pack["release"], "format": pack["format"],
                "lufs": pack["lufs"], "sounds": []}
    credits = []
    for snd in pack["sounds"]:
        if args.only and snd["id"] not in args.only:
            continue
        pieces, sources = [], []
        for src in snd["sources"]:
            sid = str(src["id"])
            entry = lock.get(sid)
            if entry is None:
                sys.exit(f"{snd['id']}: source {sid} isn't fetched (pack.py fetch)")
            path = os.path.join(CACHE, entry["file"])
            if not os.path.exists(path) or sha256(path) != entry["sha256"]:
                sys.exit(f"{snd['id']}: {path} isn't the locked file (pack.py fetch)")
            x = loops.decode(path)
            s, e = src.get("from", 0), src.get("to")
            x = x[int(s * loops.RATE):int(e * loops.RATE) if e else None]
            pieces.append(x)
            sources.append({k: entry[k] for k in ("url", "name", "author", "licence", "licence_url", "sha256", "kind")}
                           | {"from_s": s, "to_s": e})
            if entry["licence"].startswith("CC BY"):
                credits.append(f'"{entry["name"]}" by {entry["author"]} ({entry["url"]}), '
                               f'{entry["licence"]} ({entry["licence_url"]}): {snd["title"]}, '
                               f'cut, joined, looped, filtered and level-matched.')
        x = loops.join(pieces)
        loop, report = loops.process(x, snd.get("minutes", 10) * 60, pack["lufs"])
        name = snd["file"]
        out = os.path.join(args.out, name)
        loops.encode(loop, out, pack["format"]["ffmpeg"].split())
        manifest["sounds"].append({
            "id": snd["id"], "title": snd["title"], "file": name, "sha256": sha256(out),
            "size": os.path.getsize(out), "why": snd.get("why", ""), "sources": sources, "report": report,
        })
        print(f'{snd["id"]}: {report["loop_s"]:.0f} s, {report["lufs"]} LUFS, {report["true_peak_dbtp"]} dBTP, '
              f'{report["transients"]} transients and {report["spikes"]} spikes in the source, '
              f'{report["events_left_in_loop"]} left; seam {report["seam_db"]} dB '
              f'(inside: median {report["inside_median_db"]}, p95 {report["inside_p95_db"]})')
    save(os.path.join(args.out, "manifest.json"), manifest)
    # the companion's built-in list (companion/internal/sounds/nature.json)
    nature = {"release": pack["release"], "sounds": [{
        "id": s["id"], "title": s["title"], "file": s["file"], "sha256": s["sha256"], "size": s["size"],
        "credit": "; ".join(f'"{x["name"]}" by {x["author"]} ({x["url"]}), {x["licence"]}' for x in s["sources"]),
    } for s in manifest["sounds"]]}
    if not args.only:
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
    s = sub.add_parser("search")
    s.add_argument("query")
    s.add_argument("--min-seconds", type=int, default=300)
    s.add_argument("-n", type=int, default=30)
    b = sub.add_parser("build")
    b.add_argument("out")
    b.add_argument("--only", nargs="*")
    a = ap.parse_args()
    return {"fetch": fetch, "search": search, "build": build}[a.cmd](a)


if __name__ == "__main__":
    sys.exit(main())
