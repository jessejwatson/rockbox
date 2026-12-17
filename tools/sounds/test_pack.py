# SPDX-License-Identifier: GPL-2.0-or-later
"""pack.py's downloads, from a server here."""
import http.server
import os
import re
import tempfile
import threading
import unittest

import pack

BODY = os.urandom(9 << 20)


class Server(http.server.BaseHTTPRequestHandler):
    asked = []
    cut = False  # the next piece stops half way
    throttle = False

    def log_message(self, *a):
        pass

    def do_GET(self):
        a, b = map(int, re.match(r"bytes=(\d+)-(\d+)", self.headers["Range"]).groups())
        Server.asked.append((a, b + 1))
        if Server.throttle and b > 0:
            self.send_response(429)
            self.end_headers()
            self.wfile.write(b'{"detail": "500/day"}')
            return
        self.send_response(206)
        self.send_header("Content-Range", f"bytes {a}-{b}/{len(BODY)}")
        self.send_header("Content-Length", str(b + 1 - a))
        self.end_headers()
        body = BODY[a:b + 1]
        if Server.cut and b > 0:
            Server.cut = False
            body = body[:len(body) // 2]
        self.wfile.write(body)


class Download(unittest.TestCase):
    def setUp(self):
        Server.asked, Server.cut, Server.throttle = [], False, False
        self.srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Server)
        threading.Thread(target=self.srv.serve_forever, daemon=True).start()
        self.url = f"http://127.0.0.1:{self.srv.server_port}/x"
        self.dir = tempfile.TemporaryDirectory()
        self.path = os.path.join(self.dir.name, "x.wav")

    def tearDown(self):
        self.srv.shutdown()
        self.srv.server_close()
        self.dir.cleanup()

    def check(self):
        with open(self.path, "rb") as f:
            self.assertEqual(f.read(), BODY)

    def test_few_requests(self):
        pack.download(self.url, self.path)
        self.check()
        self.assertLessEqual(len(Server.asked), pack.PARTS + 1)

    def test_goes_on_from_what_arrived(self):
        parts = f"{self.path}.{len(BODY)}.parts"
        os.makedirs(parts)
        for a, b in ((0, 4 << 20), (6 << 20, 7 << 20)):  # two pieces from before
            with open(os.path.join(parts, f"{a:012d}"), "wb") as f:
                f.write(BODY[a:b])
        pack.download(self.url, self.path)
        self.check()
        self.assertEqual(sum(b - a for a, b in Server.asked[1:]), 4 << 20)

    def test_cut_short(self):
        Server.cut = True
        pack.download(self.url, self.path)
        self.check()

    def test_throttled_is_not_asked_again(self):
        Server.throttle = True
        with self.assertRaises(pack.Throttled):
            pack.download(self.url, self.path)
        self.assertLessEqual(len(Server.asked), pack.PARTS + 1)
        self.assertFalse(os.path.exists(self.path))


if __name__ == "__main__":
    unittest.main()
