"""Philips Hue plugin for StreamController. The Hue logic lives in hue-deckd."""

import atexit
import os
import threading

from gi.repository import GLib
from src.backend.DeckManagement.InputIdentifier import Input
from src.backend.PluginManager.ActionHolder import ActionHolder
from src.backend.PluginManager.ActionInputSupport import ActionInputSupport
from src.backend.PluginManager.PluginBase import PluginBase

# Relative imports keep these modules apart from those of other plugins.
from .huedeck.actions import LightAction, SceneAction
from .huedeck.bridge_settings import BridgeSettings
from .huedeck.credentials import KeyStore
from .huedeck.daemon import Daemon, find_binary
from .huedeck.hub import DISCONNECTED, Hub


class HuePlugin(PluginBase):
    def __init__(self):
        super().__init__()
        self.has_plugin_settings = True
        self.locale_manager.set_fallback_language("en_US")

        self.hub = Hub()
        self.keys = KeyStore(os.path.join(os.path.dirname(self.settings_path), "bridge.key"))
        self.daemon = Daemon(
            [find_binary(os.path.join(self.PATH, "bin")), "serve"],
            on_start=self._configure,
            on_state=lambda state: GLib.idle_add(self.hub.publish, state),
            on_stop=lambda: GLib.idle_add(self.hub.disconnect, "daemon"),
        )

        # The suffixes are saved in the pages of the user and must not change.
        self._add_action(LightAction, "ToggleLight", "light.name", dial=ActionInputSupport.SUPPORTED)
        self._add_action(SceneAction, "Scene", "scene.name", dial=ActionInputSupport.UNTESTED)
        self.register(plugin_name=self.locale_manager.get("plugin.name"))
        if self.registered:
            atexit.register(self.daemon.stop)
            self.daemon.start()

    def _add_action(self, action: type, suffix: str, name: str, dial: ActionInputSupport) -> None:
        self.add_action_holder(
            ActionHolder(
                plugin_base=self,
                action_base=action,
                action_id_suffix=suffix,
                action_name=self.locale_manager.get(name),
                action_support={
                    Input.Key: ActionInputSupport.SUPPORTED,
                    Input.Dial: dial,
                    Input.Touchscreen: ActionInputSupport.UNSUPPORTED,
                },
            )
        )

    def get_settings_area(self):
        return BridgeSettings(self)

    def on_uninstall(self) -> None:
        self.daemon.stop()
        super().on_uninstall()
        # The app deletes the target of a linked plugin, which is the clone of the
        # user. Leave an empty folder for it to delete instead.
        if os.path.islink(self.PATH):
            os.unlink(self.PATH)
            os.mkdir(self.PATH)

    def bridge(self) -> dict | None:
        """Address and pin of the paired Bridge. The key is stored elsewhere."""
        return self.get_settings().get("bridge")

    def save_bridge(self, credentials: dict) -> None:
        previous = self.bridge()
        bridge = {"address": credentials["address"], "pin": credentials["pin"]}
        self._save_setting(bridge)

        def store():
            if previous is not None and previous["pin"] != bridge["pin"]:
                self.keys.delete(previous["pin"])
            self.keys.save(bridge["pin"], credentials["key"])
            self.daemon.call("configure", bridge=credentials)

        threading.Thread(target=store, name="hue-save-key", daemon=True).start()

    def forget_bridge(self) -> None:
        bridge = self.bridge()
        self._save_setting(None)
        self.daemon.call("configure", bridge=None)
        self.hub.publish(dict(DISCONNECTED))
        if bridge is not None:
            threading.Thread(target=self.keys.delete, args=(bridge["pin"],), daemon=True).start()

    def _save_setting(self, bridge: dict | None) -> None:
        settings = self.get_settings()
        settings["bridge"] = bridge
        settings["first-setup"] = False
        self.first_setup = False
        self.set_settings(settings)

    def _configure(self) -> None:
        """Runs on the daemon thread every time the process starts."""
        bridge = self.bridge()
        key = self.keys.load(bridge["pin"]) if bridge else None
        self.daemon.call("configure", bridge={**bridge, "key": key} if key else None)
