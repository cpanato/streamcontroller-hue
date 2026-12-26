import stat

from huedeck.credentials import KeyStore


class MemoryKeyring:
    def __init__(self):
        self.data = {}

    def save(self, pin, key):
        self.data[pin] = key

    def load(self, pin):
        return self.data.get(pin)

    def delete(self, pin):
        self.data.pop(pin, None)


class BrokenKeyring(MemoryKeyring):
    def save(self, pin, key):
        raise RuntimeError("no secret service")


def test_keyring_is_preferred(tmp_path):
    path = tmp_path / "bridge.key"
    store = KeyStore(str(path), MemoryKeyring)
    store.save("pin", "synthetic")
    assert store.load("pin") == "synthetic"
    assert not path.exists()
    store.delete("pin")
    assert store.load("pin") is None


def test_private_file_when_keyring_fails(tmp_path):
    path = tmp_path / "settings" / "bridge.key"
    store = KeyStore(str(path), BrokenKeyring)
    store.save("pin", "synthetic")
    assert store.load("pin") == "synthetic"
    assert stat.S_IMODE(path.stat().st_mode) == 0o600
    store.delete("pin")
    assert not path.exists()
