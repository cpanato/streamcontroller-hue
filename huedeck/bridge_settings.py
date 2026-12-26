"""Plugin settings: find, pair and forget the Bridge."""

import gi

gi.require_version("Gtk", "4.0")
gi.require_version("Adw", "1")
from gi.repository import Adw, GLib, Gtk


class BridgeSettings(Adw.PreferencesGroup):
    def __init__(self, plugin):
        super().__init__(title=plugin.locale_manager.get("bridge.title"))
        self._plugin = plugin
        self._text = plugin.locale_manager.get
        self._found: dict | None = None
        self._message: str | None = None

        self._address = Adw.EntryRow(title=self._text("bridge.address"))
        self._address.set_text((plugin.bridge() or {}).get("address", ""))
        self._address.connect("changed", self._on_address_changed)
        self._button = Gtk.Button(valign=Gtk.Align.CENTER, css_classes=["suggested-action"])
        self._button.connect("clicked", self._on_clicked)
        self._address.add_suffix(self._button)

        self._status = Adw.ActionRow(title=self._text("bridge.status"), subtitle_selectable=True)
        self._status.set_use_markup(False)

        self._forget = Adw.ActionRow(
            title=self._text("bridge.forget"), subtitle=self._text("bridge.forget.subtitle")
        )
        forget_button = Gtk.Button(
            icon_name="user-trash-symbolic", valign=Gtk.Align.CENTER, css_classes=["destructive-action"]
        )
        forget_button.connect("clicked", self._on_forget)
        self._forget.add_suffix(forget_button)

        for row in (self._address, self._status, self._forget):
            self.add(row)
        plugin.hub.add_view(self)
        self._refresh()

    def on_hue_state(self):
        self._refresh()

    def _refresh(self):
        self._button.set_label(self._text("bridge.pair" if self._found else "bridge.find"))
        self._forget.set_visible(self._plugin.bridge() is not None)
        state = self._plugin.hub.state
        if self._message is not None:
            text = self._message
        elif state["connected"]:
            text = self._text("bridge.status.connected")
        elif state["reason"] == "daemon":
            text = self._text("error.daemon")
        elif self._plugin.bridge() is None:
            text = self._text("bridge.status.unpaired")
        else:
            text = self._text(f"error.{state['reason'] or 'unreachable'}")
        self._status.set_subtitle(text)

    def _on_address_changed(self, _):
        self._found = None
        self._message = None
        self._refresh()

    def _on_clicked(self, _):
        if self._found:
            self._start(
                self._plugin.daemon.call("pair", address=self._found["address"], pin=self._found["pin"]),
                self._on_paired,
            )
        else:
            self._start(self._plugin.daemon.call("probe", address=self._address.get_text().strip()), self._on_found)

    def _start(self, future, on_success):
        self._message = self._text("bridge.status.working")
        self._button.set_sensitive(False)
        self._refresh()
        future.add_done_callback(lambda done: GLib.idle_add(self._finish, done, on_success))

    def _finish(self, future, on_success):
        self._button.set_sensitive(True)
        error = future.exception()
        if error is None:
            on_success(future.result())
        else:
            self._message = self._text(f"error.{error.kind}")
        self._refresh()

    def _on_found(self, info: dict):
        self._found = info
        self._message = self._text("bridge.found" if info["verified"] else "bridge.found.unverified").format(**info)

    def _on_paired(self, credentials: dict):
        self._found = None
        self._message = None
        self._plugin.save_bridge(credentials)

    def _on_forget(self, _):
        self._found = None
        self._message = None
        self._plugin.forget_bridge()
        self._refresh()
