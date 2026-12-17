# SPDX-License-Identifier: GPL-2.0-or-later
"""pack.py's downloads, from a server here."""
import http.server
import os
import re
import tempfile
import threading
import time
import unittest
import urllib.request

import pack

BODY = os.urandom(9 << 20)


class Server(http.server.BaseHTTPRequestHandler):
    asked = []
    cut = False  # the next piece stops half way
    throttle = False
    redirect = False

    def log_message(self, *a):
        pass

    def do_GET(self):
        a, b = map(int, re.match(r"bytes=(\d+)-(\d+)", self.headers["Range"]).groups())
        Server.asked.append((a, b + 1))
        if Server.redirect and self.path == "/x":
            self.send_response(302)
            self.send_header("Location", "/y")
            self.end_headers()
            return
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
        Server.asked, Server.cut, Server.throttle, Server.redirect = [], False, False, False
        self.srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Server)
        threading.Thread(target=self.srv.serve_forever, daemon=True).start()
        self.url = f"http://127.0.0.1:{self.srv.server_port}/x"
        self.dir = tempfile.TemporaryDirectory()
        self.path = os.path.join(self.dir.name, "x.wav")
        self.log = os.path.join(self.dir.name, "requests")  # never the real one
        self.old = pack.budget, pack.opener, pack.PER_MINUTE
        pack.PER_MINUTE = 1000
        self.restart()

    def restart(self):
        """What a new run of pack.py starts with."""
        pack.budget = pack.Budget(self.log)
        pack.opener = urllib.request.build_opener(pack.budget)

    def sent_before(self, n, ago):
        with open(self.log, "a") as f:
            f.writelines(f"{time.time() - ago} before\n" for _ in range(n))

    def tearDown(self):
        pack.budget, pack.opener, pack.PER_MINUTE = self.old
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
        n = len(Server.asked)
        self.assertLessEqual(n, pack.PARTS + 1)
        self.assertFalse(os.path.exists(self.path))
        with self.assertRaises(pack.Throttled):  # nor anything else in this run
            pack.download(self.url, self.path)
        self.assertEqual(len(Server.asked), n)

    def test_every_request_is_counted(self):
        Server.cut = True  # so one piece is asked for again
        pack.download(self.url, self.path)
        self.assertEqual(len(pack.budget.sent()), len(Server.asked))

    def test_a_redirect_is_counted(self):
        Server.redirect = True
        pack.download(self.url, self.path)
        self.check()
        self.assertEqual(len(pack.budget.sent()), len(Server.asked))

    def test_the_budget_stops(self):
        self.sent_before(pack.BUDGET - 4, 60 * 60)
        self.restart()
        with self.assertRaises(pack.OverBudget):
            pack.download(self.url, self.path)
        self.assertEqual(len(Server.asked), 4)  # not one over, with all the threads
        self.restart()
        with self.assertRaises(pack.OverBudget):
            pack.download(self.url, self.path)
        self.assertEqual(len(Server.asked), 4)

    def test_the_budget_is_of_24_hours(self):
        self.sent_before(pack.BUDGET, pack.DAY + 5)
        pack.download(self.url, self.path)
        self.check()

    def test_a_damaged_count_is_an_error(self):
        with open(self.log, "w") as f:
            f.write("rubbish\n")
        with self.assertRaises(ValueError):
            pack.download(self.url, self.path)
        self.assertEqual(Server.asked, [])


if __name__ == "__main__":
    unittest.main()
