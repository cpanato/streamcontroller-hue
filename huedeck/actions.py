"""Keys that control lights, groups and scenes."""

import time

import gi

gi.require_version("Gtk", "4.0")
gi.require_version("Adw", "1")
from gi.repository import Adw, GLib, Gtk
from src.backend.DeckManagement.InputIdentifier import Input
from src.backend.PluginManager.ActionBase import ActionBase

from .hub import GROUP, LIGHT, SCENE, target_labels, target_status

SETTINGS_SCHEMA = 1
ERROR_SECONDS = 2
CONFIRMATION_SECONDS = 1
OPERATIONS = ["toggle", "on", "off", "brightness"]
DEFAULT_BRIGHTNESS = 50
DEFAULT_DIAL_STEP = 5


class HueAction(ActionBase):
    """Key bound to one target. Subclasses say which types and what to run."""

    TYPES: tuple[str, ...] = ()
    OPERATION = ""
    TITLE = ""

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self.has_configuration = True
        self._shown: tuple[str, str | None] | None = None
        self._row: Adw.ComboRow | None = None
        self._row_ids: list[str | None] = []
        self._row_labels: list[str] = []
        self._row_loading = False

    def command(self, config: dict) -> dict:
        return {"operation": self.OPERATION, "type": config["type"], "id": config["target"]}

    def icon(self) -> str:
        raise NotImplementedError

    def label(self) -> str | None:
        """Returns the text under the icon, or None to leave the labels alone."""
        return None

    def on_success(self) -> None:
        """Runs on the UI thread after the Bridge accepted the command."""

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
        config = self.config()
        if config.get("target") is None:
            GLib.idle_add(self._show_failure)
            return
        self._run(self.command(config))

    def _run(self, command: dict) -> None:
        self.plugin_base.daemon.call("run", **command).add_done_callback(
            lambda future: GLib.idle_add(self.on_success if future.exception() is None else self._show_failure)
        )

    def on_hue_state(self):
        self._draw()
        self._load_row()

    def config(self) -> dict:
        settings = self.get_settings() or {}
        return settings if settings.get("schema") == SETTINGS_SCHEMA else {}

    def update_config(self, **changes) -> None:
        self.set_settings({"operation": self.OPERATION, **self.config(), "schema": SETTINGS_SCHEMA, **changes})
        self._draw()
        self._load_row()

    def target(self) -> dict | None:
        return self.plugin_base.hub.target(self.config().get("target"))

    def text(self, key: str) -> str:
        return self.plugin_base.locale_manager.get(key)

    def _show_failure(self):
        if self.on_ready_called and self.get_is_present():
            self.show_error(duration=ERROR_SECONDS)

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
        icon, label = shown = self.icon(), self.label()
        if shown == self._shown:
            return
        path = self.get_asset_path(f"{icon}.png")
        # The icons fill the key and leave room for a label at the bottom.
        self.set_media(media_path=path, size=1.0)
        if label is not None:
            self.set_bottom_label(label)
        self._shown = shown

    def get_config_rows(self) -> list[Adw.PreferencesRow]:
        self._row = Adw.ComboRow(
            title=self.text(self.TITLE),
            enable_search=True,
            search_match_mode=Gtk.StringFilterMatchMode.SUBSTRING,
            expression=Gtk.PropertyExpression.new(Gtk.StringObject, None, "string"),
        )
        self._row_ids, self._row_labels = [], []
        self._load_row()
        self._row.connect("notify::selected", self._on_selected)
        return [self._row]

    def warning(self) -> str:
        """Returns the text shown under the selector."""
        hub, selected = self.plugin_base.hub, self.config().get("target")
        if hub.state["connected"] and selected is not None and hub.target(selected) is None:
            return self.text("target.removed")
        return ""

    def _load_row(self):
        if self._row is None:
            return
        selected = self.config().get("target")
        targets = [t for t in self.plugin_base.hub.state["targets"] if t["type"] in self.TYPES]
        ids = [None] + [t["id"] for t in targets]
        labels = [self.text("target.choose")] + target_labels(targets, self.text)
        if selected not in ids:
            ids.append(selected)
            labels.append(self.text("target.unlisted"))

        self._row.set_subtitle(self.warning())
        if ids == self._row_ids and labels == self._row_labels:
            return
        self._row_ids, self._row_labels = ids, labels
        # Filling the list moves the selection, which is not a choice by the user.
        self._row_loading = True
        self._row.set_model(Gtk.StringList.new(labels))
        self._row.set_selected(ids.index(selected))
        self._row_loading = False

    def _on_selected(self, row, _):
        index = row.get_selected()
        if self._row_loading or index >= len(self._row_ids):
            return
        chosen = self.plugin_base.hub.target(self._row_ids[index])
        if chosen is not None:
            self.update_config(target=chosen["id"], type=chosen["type"])


class LightAction(HueAction):
    TYPES = (GROUP, LIGHT)
    OPERATION = "toggle"
    TITLE = "light.target.title"

    def is_dial(self) -> bool:
        return isinstance(self.input_ident, Input.Dial)

    def event_callback(self, event, data=None):
        if event == Input.Dial.Events.TURN_CW:
            self._turn(1)
        elif event == Input.Dial.Events.TURN_CCW:
            self._turn(-1)
        elif event == Input.Dial.Events.SHORT_TOUCH_PRESS:
            self.on_key_down()
        else:
            super().event_callback(event, data)

    def _turn(self, direction: int) -> None:
        config = self.config()
        if config.get("target") is None:
            GLib.idle_add(self._show_failure)
            return
        delta = direction * config.get("dial_step", DEFAULT_DIAL_STEP)
        self._run({"operation": "adjust", "type": config["type"], "id": config["target"], "delta": delta})

    def label(self) -> str | None:
        if not self.is_dial():
            return None
        target = self.target()
        if target_status(self.plugin_base.hub.state, target) != "on" or not target["dimmable"]:
            return ""
        return f"{round(target['brightness'])}%"

    def icon(self) -> str:
        target = self.target()
        if self.config().get("type") == GROUP:
            kind = "group"
        elif target is not None and target.get("kind") == "plug":
            kind = "plug"
        else:
            kind = "light"
        return f"{kind}-{target_status(self.plugin_base.hub.state, target)}"

    def command(self, config: dict) -> dict:
        command = super().command(config)
        command["operation"] = config.get("operation", self.OPERATION)
        if command["operation"] == "brightness":
            command["brightness"] = config.get("brightness", DEFAULT_BRIGHTNESS)
        return command

    def warning(self) -> str:
        target = self.target()
        needs_dimming = self.is_dial() or self.config().get("operation") == "brightness"
        if target is not None and not target["dimmable"] and needs_dimming:
            return self.text("light.not_dimmable")
        return super().warning()

    def get_config_rows(self) -> list[Adw.PreferencesRow]:
        config = self.config()
        operation = config.get("operation", self.OPERATION)
        operations = Adw.ComboRow(
            title=self.text("light.operation.title"),
            model=Gtk.StringList.new([self.text(f"light.operation.{name}") for name in OPERATIONS]),
            selected=OPERATIONS.index(operation),
        )
        brightness = Adw.SpinRow.new_with_range(1, 100, 1)
        brightness.set_title(self.text("light.brightness.title"))
        brightness.set_value(config.get("brightness", DEFAULT_BRIGHTNESS))
        brightness.set_visible(operation == "brightness")

        def on_operation(row, _):
            chosen = OPERATIONS[row.get_selected()]
            brightness.set_visible(chosen == "brightness")
            self.update_config(operation=chosen)

        operations.connect("notify::selected", on_operation)
        brightness.connect("notify::value", lambda row, _: self.update_config(brightness=int(row.get_value())))
        rows = [*super().get_config_rows(), operations, brightness]
        if self.is_dial():
            step = Adw.SpinRow.new_with_range(1, 25, 1)
            step.set_title(self.text("light.dial_step.title"))
            step.set_value(config.get("dial_step", DEFAULT_DIAL_STEP))
            step.connect("notify::value", lambda row, _: self.update_config(dial_step=int(row.get_value())))
            rows.append(step)
        return rows


class SceneAction(HueAction):
    """Activates a scene. The Bridge may leave it at any time, so the key only
    confirms the activation for a moment."""

    TYPES = (SCENE,)
    OPERATION = "recall"
    TITLE = "scene.target.title"

    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self._confirm_until = 0.0

    def icon(self) -> str:
        if target_status(self.plugin_base.hub.state, self.target()) == "unavailable":
            return "scene-unavailable"
        return "scene-done" if time.monotonic() < self._confirm_until else "scene"

    def label(self) -> str | None:
        """Returns the text under the icon, or None to leave the labels alone."""
        return None

    def on_success(self) -> None:
        self._confirm_until = time.monotonic() + CONFIRMATION_SECONDS
        self._draw()
        GLib.timeout_add(CONFIRMATION_SECONDS * 1000 + 50, self._draw)
