"""Runs hue-deckd and speaks its line-delimited JSON protocol."""

import json
import os
import platform
import subprocess
import threading
from concurrent.futures import Future

from loguru import logger as log

PROTOCOL = 5
MAX_BACKOFF = 30.0
ARCHITECTURES = {"x86_64": "amd64", "aarch64": "arm64"}


class HueError(Exception):
    def __init__(self, kind: str, message: str = ""):
        super().__init__(f"{kind}: {message}")
        self.kind = kind


def find_binary(folder: str) -> str:
    """Returns the hue-deckd for this computer.

    The StreamController store installs one binary for each architecture and drops
    their executable bit.
    """
    path = os.path.join(folder, "hue-deckd")
    if not os.path.exists(path):
        machine = platform.machine()
        path = f"{path}-{ARCHITECTURES.get(machine, machine)}"
    try:
        if not os.access(path, os.X_OK):
            os.chmod(path, 0o755)
    except OSError as e:
        log.error(f"Hue: cannot prepare {path}: {e}")
    return path


class Daemon:
    """Keeps one hue-deckd process alive.

    Callbacks run on a background thread. Calls that were pending when the
    process stopped fail with kind "daemon" and are never sent again.
    """

    def __init__(self, command: list[str], on_start, on_state, on_stop, min_backoff: float = 1.0):
        self._command = command
        self._on_start = on_start
        self._on_state = on_state
        self._on_stop = on_stop
        self._min_backoff = min_backoff
        self._lock = threading.Lock()
        self._process: subprocess.Popen | None = None
        self._pending: dict[int, Future] = {}
        self._next_id = 0
        self._stopping = threading.Event()

    def start(self) -> None:
        threading.Thread(target=self._supervise, name="hue-deckd", daemon=True).start()

    def stop(self) -> None:
        self._stopping.set()
        with self._lock:
            process = self._process
        if process is not None:
            process.terminate()

    def call(self, method: str, **params) -> Future:
        """Sends a request. The future resolves on a background thread."""
        future: Future = Future()
        with self._lock:
            if self._process is not None:
                self._next_id += 1
                self._pending[self._next_id] = future
                line = json.dumps({"id": self._next_id, "method": method, "params": params}) + "\n"
                try:
                    self._process.stdin.write(line)
                    self._process.stdin.flush()
                    return future
                except (OSError, ValueError):
                    self._pending.pop(self._next_id, None)
        future.set_exception(HueError("daemon", "hue-deckd is not running"))
        return future

    def _supervise(self) -> None:
        backoff = self._min_backoff
        while not self._stopping.is_set():
            if self._run_once():
                backoff = self._min_backoff
            if self._stopping.wait(backoff):
                return
            backoff = min(backoff * 2, MAX_BACKOFF)

    def _run_once(self) -> bool:
        """Runs the process until it exits. Returns whether it ever worked."""
        try:
            process = subprocess.Popen(
                self._command,
                stdin=subprocess.PIPE,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
                encoding="utf-8",
            )
        except OSError as error:
            log.error(f"Hue: cannot start hue-deckd: {error}")
            self._guard(self._on_stop)
            return False
        threading.Thread(target=self._log_stderr, args=(process,), name="hue-deckd-log", daemon=True).start()

        worked = False
        for line in process.stdout:
            try:
                message = json.loads(line)
            except ValueError:
                log.error("Hue: ignoring malformed message from hue-deckd")
                continue
            if message.get("event") == "hello":
                if message.get("protocol") != PROTOCOL:
                    log.error("Hue: hue-deckd speaks another protocol version, run make build")
                    process.terminate()
                    break
                with self._lock:
                    self._process = process
                if self._stopping.is_set():
                    process.terminate()
                worked = True
                self._guard(self._on_start)
            elif message.get("event") == "state":
                self._guard(self._on_state, message["state"])
            else:
                self._resolve(message)

        with self._lock:
            self._process = None
            pending, self._pending = self._pending, {}
        # Closing stdin also ends a process that stopped talking.
        try:
            process.stdin.close()
        except OSError:
            pass
        process.wait()
        for future in pending.values():
            future.set_exception(HueError("daemon", "hue-deckd stopped"))
        self._guard(self._on_stop)
        return worked

    def _resolve(self, message: dict) -> None:
        with self._lock:
            future = self._pending.pop(message.get("id"), None)
        if future is None:
            return
        error = message.get("error")
        if error:
            future.set_exception(HueError(error.get("kind", "rejected"), error.get("message", "")))
        else:
            future.set_result(message.get("result"))

    @staticmethod
    def _guard(callback, *args) -> None:
        try:
            callback(*args)
        except Exception as error:  # A faulty listener must not kill the reader.
            log.exception(f"Hue: callback failed: {error}")

    @staticmethod
    def _log_stderr(process: subprocess.Popen) -> None:
        for line in process.stderr:
            log.info(f"hue-deckd: {line.rstrip()}")
