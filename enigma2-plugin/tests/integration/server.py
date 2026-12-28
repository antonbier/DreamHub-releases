# -*- coding: utf-8 -*-
# Starts the backend built from this tree in mock mode on a free loopback port (never 8090 or 8765), with an empty data directory,
# the recording locations of the fixture tree T (DREAMHUB_MOCK_LOCATIONS, a test-only hook) and two household profiles: the
# admin (with a PIN, the "test login") and a viewer. Python 3 only; the plugin code under test is Python 2/3.
import json
import os
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

PIN = "4711"
FORBIDDEN_PORTS = (8090, 8765, 8766, 8767, 80)


def free_port():
    while True:
        s = socket.socket()
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]
        s.close()
        if port not in FORBIDDEN_PORTS:
            return port


class Backend(object):
    def __init__(self, binary, locations):
        self.binary = binary
        self.locations = list(locations)  # absolute paths, the missing one included
        self.port = free_port()
        self.base = "http://127.0.0.1:%d" % self.port
        self.data = tempfile.mkdtemp(prefix="dh-t2-data-")
        self.proc = None
        self.admin = self.viewer = None
        self.log = os.path.join(self.data, "backend.log")
        self.playlog = os.path.join(self.data, "play.log")

    def start(self):
        env = dict(os.environ)
        env.update({"DREAMHUB_MODE": "mock", "DREAMHUB_LISTEN_ADDR": "127.0.0.1:%d" % self.port, "DREAMHUB_TLS_ADDR": "off",
                    "DREAMHUB_TUNER_ADDR": "off", "DREAMHUB_DATA_DIR": self.data, "DREAMHUB_MOCK_LOCATIONS": ":".join(self.locations),
                    "DREAMHUB_ENABLE_DEVICE_WRITES": "1", "DREAMHUB_MOCK_PLAYLOG": self.playlog})
        for k in ("DREAMHUB_WEBCONTROL_URL", "DREAMHUB_MOCK_DEMO", "DREAMHUB_MOCK_BIGDATA"):
            env.pop(k, None)
        self.logf = open(self.log, "ab")
        self.proc = subprocess.Popen([self.binary], cwd=self.data, env=env, stdout=self.logf, stderr=self.logf)
        for _ in range(100):
            try:
                self.call("GET", "/api/v1/profiles")
                break
            except urllib.error.HTTPError:
                break
            except Exception:
                time.sleep(0.1)
        else:
            raise RuntimeError("backend did not start, see " + self.log)
        self._setup_profiles()

    def stop(self):
        if self.proc is not None:
            self.proc.terminate()
            try:
                self.proc.wait(10)
            except Exception:
                self.proc.kill()
            self.proc = None
            self.logf.close()

    def cleanup(self):
        self.stop()
        shutil.rmtree(self.data, ignore_errors=True)

    def call(self, method, path, body=None, token=None, headers=None, raw=False):
        """(status, parsed JSON or bytes). The CSRF header and a loopback Host are always sent."""
        h = {"X-DreamHub-Request": "1", "Content-Type": "application/json"}
        if token:
            h["X-DreamHub-Profile"] = token
        h.update(headers or {})
        data = json.dumps(body).encode("utf-8") if body is not None else None
        req = urllib.request.Request(self.base + path, data=data, method=method, headers=h)
        try:
            with urllib.request.urlopen(req, timeout=30) as r:
                status, b = r.status, r.read()
        except urllib.error.HTTPError as e:
            status, b = e.code, e.read()
        if raw:
            return status, b
        try:
            return status, json.loads(b.decode("utf-8")) if b else None
        except ValueError:
            return status, b

    def _setup_profiles(self):
        # the admin gets a PIN first (admin profiles need one once there is a second profile), then logs in
        self.call("PATCH", "/api/v1/profiles/1", {"pin": PIN})
        st, r = self.call("POST", "/api/v1/profiles/1/session", {"pin": PIN})
        assert st == 200, (st, r)
        self.admin_login = r["token"]
        st, r = self.call("POST", "/api/v1/profiles", {"name": "viewer", "role": "user", "color": "blue"}, self.admin_login)
        assert st == 201, (st, r)
        self.viewer_id = r["id"]
        self.admin = self.tv_token(1)
        self.viewer = self.tv_token(self.viewer_id)

    def tv_token(self, profile_id):
        """The TV's session token for a profile (the household's `tv.profile` decides who the TV is)."""
        st, r = self.call("PATCH", "/api/v1/settings", {"values": {"tv.profile": profile_id}}, self.admin_login)
        assert st == 200, (st, r)
        st, r = self.call("POST", "/api/v1/tv/session", {})
        assert st == 200 and r.get("token"), (st, r)
        return r["token"]

    def plays(self):
        """What the mock player was told to play: [(service reference, start ms)] in order."""
        try:
            with open(self.playlog, "rb") as f:
                lines = f.read().decode("utf-8", "surrogateescape").splitlines()
        except IOError:
            return []
        return [(l.split("\t")[0], int(l.split("\t")[1])) for l in lines if l]
