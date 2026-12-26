"""Runs the real hue-deckd against the simulated Bridge."""

import queue
import subprocess
from pathlib import Path

import pytest

from huedeck.daemon import Daemon, HueError

BIN = Path(__file__).resolve().parent.parent / "bin"
DESK = "11111111-1111-4111-8111-111111111111"


class Bridge:
    def __init__(self):
        self.process = subprocess.Popen(
            [BIN / "fake-bridge"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True
        )
        self.address, self.pin = self.process.stdout.readline().split()

    def send(self, command):
        self.process.stdin.write(command + "\n")
        self.process.stdin.flush()

    def writes(self):
        self.send("writes")
        return self.process.stdout.readline().split()


@pytest.fixture
def bridge():
    fake = Bridge()
    yield fake
    fake.process.kill()
    fake.process.wait()


class Client:
    def __init__(self):
        self.events = queue.Queue()
        self.daemon = Daemon(
            [str(BIN / "hue-deckd"), "serve"],
            on_start=lambda: self.events.put("start"),
            on_state=self.events.put,
            on_stop=lambda: self.events.put("stop"),
            min_backoff=0.05,
        )
        self.daemon.start()
        assert self.events.get(timeout=5) == "start"

    def until(self, wanted):
        while True:
            event = self.events.get(timeout=5)
            if wanted(event):
                return event

    def until_light(self, on):
        def matches(event):
            return (
                isinstance(event, dict)
                and event["connected"]
                and any(light["id"] == DESK and light["on"] == on for light in event["targets"])
            )

        return self.until(matches)


@pytest.fixture
def client():
    c = Client()
    yield c
    c.daemon.stop()


def connect(bridge, client):
    bridge.send("press")
    credentials = client.daemon.call("pair", address=bridge.address, pin=bridge.pin).result(5)
    client.daemon.call("configure", bridge=credentials).result(5)
    client.until_light(False)
    return credentials


def test_toggle_and_external_change(bridge, client):
    connect(bridge, client)
    client.daemon.call("run", operation="toggle", type="light", id=DESK).result(5)
    client.until_light(True)
    bridge.send("off")
    client.until_light(False)
    assert bridge.writes() == [f"{DESK}=true"]


def test_errors_carry_their_kind(bridge, client):
    with pytest.raises(HueError) as denied:
        client.daemon.call("pair", address=bridge.address, pin=bridge.pin).result(5)
    assert denied.value.kind == "link_button"


def test_crash_restarts_without_replaying(bridge, client):
    credentials = connect(bridge, client)
    client.daemon._process.kill()
    client.until(lambda e: e == "stop")
    client.until(lambda e: e == "start")
    client.daemon.call("configure", bridge=credentials).result(5)
    client.until_light(False)
    assert bridge.writes() == []


def test_missing_binary_fails_fast(tmp_path):
    events = queue.Queue()
    daemon = Daemon([str(tmp_path / "absent")], print, print, lambda: events.put("stop"))
    daemon.start()
    assert events.get(timeout=5) == "stop"
    with pytest.raises(HueError) as error:
        daemon.call("run", operation="toggle", type="light", id=DESK).result(1)
    assert error.value.kind == "daemon"
    daemon.stop()
