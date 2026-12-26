"""Key that toggles one light and shows its state."""

import gi

gi.require_version("Gtk", "4.0")
gi.require_version("Adw", "1")
from gi.repository import Adw, GLib, Gtk
from src.backend.PluginManager.ActionBase import ActionBase

from .hub import light_labels, light_status

SETTINGS_SCHEMA = 1
ERROR_SECONDS = 2


class ToggleLight(ActionBase):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.has_configuration = True
        self._shown: str | None = None
        self._row: Adw.ComboRow | None = None
        self._row_ids: list[str | None] = []
        self._row_labels: list[str] = []
        self._row_loading = False

    # The app calls these from its own threads, and on_ready runs again on every
    # redraw request, so each one only schedules idempotent work on the UI thread.

    def on_ready(self):
        GLib.idle_add(self._attach)

    def on_tick(self):
        GLib.idle_add(self._draw)

    def on_removed_from_cache(self):
        GLib.idle_add(self.plugin_base.hub.unsubscribe, self)
        super().on_removed_from_cache()

    def on_key_down(self):
        target = self._target()
        if target is None:
            GLib.idle_add(self._show_failure)
            return
        self.plugin_base.daemon.call("toggle", type="light", id=target).add_done_callback(self._on_toggled)

    def on_hue_state(self):
        self._draw()
        self._load_row()

    def _on_toggled(self, future):
        if future.exception() is not None:
            GLib.idle_add(self._show_failure)

    def _show_failure(self):
        if self.on_ready_called and self.get_is_present():
            self.show_error(duration=ERROR_SECONDS)

    def _target(self) -> str | None:
        settings = self.get_settings() or {}
        return settings.get("target") if settings.get("schema") == SETTINGS_SCHEMA else None

    def _attach(self):
        if self.page is None:
            return
        self.plugin_base.hub.subscribe(self)
        self._shown = None
        self._draw()

    def _draw(self):
        if not self.on_ready_called or not self.get_is_present():
            self._shown = None  # Draw again when the key is back on screen.
            return
        hub = self.plugin_base.hub
        status = light_status(hub.state, hub.light(self._target()))
        if status == self._shown:
            return
        self.set_media(media_path=self.get_asset_path(f"light-{status}.png"), size=0.8)
        self._shown = status

    def get_config_rows(self) -> list[Adw.PreferencesRow]:
        self._row = Adw.ComboRow(title=self._text("toggle.light.title"))
        self._row_ids, self._row_labels = [], []
        self._load_row()
        self._row.connect("notify::selected", self._on_selected)
        return [self._row]

    def _load_row(self):
        if self._row is None:
            return
        hub, target = self.plugin_base.hub, self._target()
        lights = hub.state["lights"]
        ids = [None] + [light["id"] for light in lights]
        labels = [self._text("toggle.light.choose")] + light_labels(lights)
        if target is not None and target not in ids:
            ids.append(target)
            labels.append(self._text("toggle.light.unlisted"))

        removed = hub.state["connected"] and target is not None and hub.light(target) is None
        self._row.set_subtitle(self._text("toggle.light.removed") if removed else "")
        if ids == self._row_ids and labels == self._row_labels:
            return
        self._row_ids, self._row_labels = ids, labels
        # Filling the list moves the selection, which is not a choice by the user.
        self._row_loading = True
        self._row.set_model(Gtk.StringList.new(labels))
        self._row.set_selected(ids.index(target))
        self._row_loading = False

    def _on_selected(self, row, _):
        index = row.get_selected()
        if self._row_loading or index >= len(self._row_ids) or self._row_ids[index] is None:
            return
        self.set_settings(
            {"schema": SETTINGS_SCHEMA, "operation": "toggle", "type": "light", "target": self._row_ids[index]}
        )
        self._draw()
        self._load_row()

    def _text(self, key: str) -> str:
        return self.plugin_base.locale_manager.get(key)
