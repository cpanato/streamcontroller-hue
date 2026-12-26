"""Stores the application key apart from any setting that may be exported."""

import os
import tempfile

from loguru import logger as log

SCHEMA = "io.github.cpanato.StreamControllerHue"


class Keyring:
    """System keyring through libsecret, which works inside the Flatpak."""

    def __init__(self):
        import gi

        gi.require_version("Secret", "1")
        from gi.repository import Secret

        self._secret = Secret
        self._schema = Secret.Schema.new(
            SCHEMA, Secret.SchemaFlags.NONE, {"pin": Secret.SchemaAttributeType.STRING}
        )

    def save(self, pin: str, key: str) -> None:
        self._secret.password_store_sync(
            self._schema, {"pin": pin}, self._secret.COLLECTION_DEFAULT, "Philips Hue Bridge", key, None
        )

    def load(self, pin: str) -> str | None:
        return self._secret.password_lookup_sync(self._schema, {"pin": pin}, None)

    def delete(self, pin: str) -> None:
        self._secret.password_clear_sync(self._schema, {"pin": pin}, None)


class KeyStore:
    """Prefers the keyring and falls back to a private file."""

    def __init__(self, fallback_path: str, keyring=Keyring):
        self._path = fallback_path
        try:
            self._keyring = keyring()
        except Exception as error:
            log.warning(f"Hue: keyring unavailable: {error}")
            self._keyring = None

    def save(self, pin: str, key: str) -> None:
        if self._keyring is not None:
            try:
                self._keyring.save(pin, key)
                if self._keyring.load(pin) == key:
                    self._delete_file()
                    return
                log.warning("Hue: keyring did not return the saved key, using a private file")
            except Exception as error:
                log.warning(f"Hue: keyring refused the key, using a private file: {error}")
        self._save_file(key)

    def load(self, pin: str) -> str | None:
        if self._keyring is not None:
            try:
                key = self._keyring.load(pin)
                if key:
                    return key
            except Exception as error:
                log.warning(f"Hue: cannot read the keyring: {error}")
        try:
            with open(self._path, encoding="utf-8") as file:
                return file.read().strip() or None
        except FileNotFoundError:
            return None

    def delete(self, pin: str) -> None:
        if self._keyring is not None:
            try:
                self._keyring.delete(pin)
            except Exception as error:
                log.warning(f"Hue: cannot delete from the keyring: {error}")
        self._delete_file()

    def _save_file(self, key: str) -> None:
        directory = os.path.dirname(self._path)
        os.makedirs(directory, exist_ok=True)
        # mkstemp creates the file with mode 0600.
        descriptor, temporary = tempfile.mkstemp(dir=directory)
        with os.fdopen(descriptor, "w", encoding="utf-8") as file:
            file.write(key)
        os.replace(temporary, self._path)

    def _delete_file(self) -> None:
        try:
            os.remove(self._path)
        except FileNotFoundError:
            pass
