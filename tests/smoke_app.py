"""Exercises the plugin with the real StreamController and GTK classes.

Runs inside the Flatpak with a temporary data directory, a simulated Bridge and
no deck. Use make smoke.
"""

import os
import subprocess
import sys
import tempfile
import time
from pathlib import Path

ROOT = Path(sys.argv.pop()).resolve()
os.chdir("/app/bin/StreamController")
sys.path.insert(0, os.getcwd())
data = tempfile.mkdtemp()
os.makedirs(f"{data}/plugins")
os.symlink(ROOT, f"{data}/plugins/io_github_cpanato_Hue")
sys.path.insert(0, data)

import gi

gi.require_version("Gtk", "4.0")
gi.require_version("Adw", "1")
import globals as gl
from gi.repository import Adw, Gdk, GLib

gl.DATA_PATH, gl.PLUGIN_DIR = data, f"{data}/plugins"
Adw.init()

from plugins.io_github_cpanato_Hue.main import HuePlugin
from src.backend.DeckManagement.InputIdentifier import Input

DESK = "11111111-1111-4111-8111-111111111111"
ICONS = {path.name for path in (ROOT / "assets").glob("*.png")}
SHELF = "22222222-2222-4222-8222-222222222222"
OFFICE = "eeeeeeee-1111-4111-8111-111111111111"
SCENE = "dddddddd-1111-4111-8111-111111111111"


def wait(what, condition):
    deadline = time.time() + 10
    while not condition():
        while GLib.MainContext.default().iteration(False):
            pass
        time.sleep(0.01)
        assert time.time() < deadline, f"timed out: {what}"
    print("ok:", what)


class Deck:
    """Stands for the DeckController and its Page."""

    class screen_saver:
        showing = False

    def __init__(self):
        self.actions, self.settings = [], {}
        self.deck_controller = self

    def get_page_for_input(self, _):
        return self

    def get_all_actions(self):
        return self.actions

    def get_action_settings(self, action_object):
        return self.settings

    def set_action_settings(self, action_object, settings):
        self.settings = settings


fake = subprocess.Popen([ROOT / "bin/fake-bridge"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
address, pin = fake.stdout.readline().split()


def bridge(command):
    fake.stdin.write(command + "\n")
    fake.stdin.flush()


plugin = HuePlugin()
assert plugin.registered, "plugin was not registered"
try:
    settings = plugin.get_settings_area()
    wait("daemon answers", lambda: plugin.daemon._process is not None)
    settings._address.set_text(address)
    settings._button.emit("clicked")
    wait("bridge found", lambda: settings._found is not None)
    unverified = plugin.locale_manager.get("bridge.found.unverified").format(**settings._found)
    assert settings._message == unverified, settings._message
    settings._button.emit("clicked")
    wait("pairing needs the button", lambda: settings._message == plugin.locale_manager.get("error.link_button"))
    bridge("press")
    settings._button.emit("clicked")
    wait("connected", lambda: plugin.hub.state["connected"])
    wait("key saved", lambda: plugin.keys.load(pin) == "synthetic-key")
    print("key stored in:", "private file" if os.path.exists(plugin.keys._path) else "keyring")
    exposed = [p for p in Path(data, "settings").rglob("*.json") if "synthetic-key" in p.read_text()]
    assert not exposed, exposed

    def add(suffix, settings=None, input_ident=None):
        """Adds a key on its own page and records what it shows."""
        deck, drawn, errors = Deck(), [], []
        deck.settings = settings or {}
        action = plugin.action_holders[f"io_github_cpanato_Hue::{suffix}"].init_and_get_action(
            deck_controller=deck, page=deck, state=0, input_ident=input_ident or Input.Key("0x0")
        )

        def set_media(media_path=None, image=None, **_):
            if image is not None:
                assert image.size == (288, 288), image.size
                drawn.append(image)
                return
            assert os.path.basename(media_path) in ICONS, media_path
            drawn.append(os.path.basename(media_path))

        action.set_media = set_media
        action.show_error = lambda **_: errors.append(True)
        deck.actions.append(action)
        return deck, action, drawn, errors

    def writes():
        bridge("writes")
        return fake.stdout.readline().split()

    deck, action, drawn, errors = add("ToggleLight")
    action.on_ready_called = True
    action.on_ready()
    action.on_update()
    wait("unconfigured key", lambda: drawn[-1:] == ["light-unavailable.png"])

    row, operation, brightness, temperature, color = action.get_config_rows()
    assert deck.settings == {}, "opening the settings changed them"
    row.set_selected(action._row_ids.index(DESK))
    assert deck.settings == {"schema": 1, "operation": "toggle", "type": "light", "target": DESK}
    wait("light off", lambda: drawn[-1] == "light-off.png")
    action.event_callback(Input.Key.Events.DOWN)
    wait("toggled on", lambda: drawn[-1] == "light-on.png")
    bridge("off")
    wait("external change", lambda: drawn[-1] == "light-off.png")
    assert not brightness.get_visible()
    operation.set_selected(3)
    assert brightness.get_visible()
    brightness.set_value(40)
    action.on_key_down()
    wait("fixed brightness", lambda: drawn[-1] == "light-on.png")
    assert writes()[-1] == f"{DESK}=true@40"
    operation.set_selected(4)
    assert temperature.get_visible() and not brightness.get_visible() and not color.get_visible()
    temperature.set_value(4000)
    action.on_key_down()
    wait("fixed temperature", lambda: writes()[-1] == f"{DESK}=true~250")
    operation.set_selected(5)
    assert color.get_visible() and not temperature.get_visible()
    chosen = Gdk.RGBA()
    chosen.parse("#0000ff")
    color.get_activatable_widget().set_rgba(chosen)
    assert deck.settings["color"] == "#0000ff", deck.settings
    action.on_key_down()
    wait("fixed color", lambda: writes()[-1] == f"{DESK}=true#0.15,0.06")
    assert drawn[-1].getpixel((2, 2))[2] > 200, "the key does not show its color"
    bridge("off")
    wait("color key of a light that is off", lambda: drawn[-1].getpixel((2, 2)) == (52, 58, 70))
    row.set_selected(action._row_ids.index(SHELF))
    for index, control in ((3, "brightness"), (4, "temperature"), (5, "color")):
        operation.set_selected(index)
        assert row.get_subtitle() == plugin.locale_manager.get(f"light.no_{control}")
    operation.set_selected(0)
    wait("plug icon", lambda: drawn[-1].startswith("plug-"))
    row.set_selected(action._row_ids.index(OFFICE))
    operation.set_selected(2)
    action.on_key_down()
    wait("room off", lambda: writes()[-1] == f"{OFFICE}=false" and drawn[-1] == "group-off.png")
    expected = {"schema": 1, "operation": "off", "type": "grouped_light", "target": OFFICE, "brightness": 40}
    expected |= {"temperature": 4000, "color": "#0000ff"}
    assert deck.settings == expected, deck.settings

    scene_deck, scene, scene_drawn, _ = add("Scene")
    scene.on_ready_called = True
    scene.on_ready()
    scene_row = scene.get_config_rows()[0]
    assert scene._row_ids == [None, SCENE], scene._row_labels
    scene_row.set_selected(1)
    assert scene_deck.settings == {"schema": 1, "operation": "recall", "type": "scene", "target": SCENE}
    wait("scene ready", lambda: scene_drawn[-1:] == ["scene.png"])
    scene.on_key_down()
    wait("scene confirmed for a moment", lambda: scene_drawn[-2:] == ["scene-done.png", "scene.png"])
    assert writes()[-1] == f"{SCENE}=active"
    scene_deck.actions = []

    dial_deck, dial, dial_drawn, dial_errors = add(
        "ToggleLight", {"schema": 1, "operation": "toggle", "type": "light", "target": DESK}, Input.Dial("0")
    )
    labels = []
    dial.set_bottom_label = labels.append
    dial.on_ready_called = True
    dial.on_ready()
    wait("dial drawn", lambda: dial_drawn and labels)
    bridge("off")
    wait("dial shows no brightness while off", lambda: labels[-1] == "")
    for _ in range(4):
        dial.event_callback(Input.Dial.Events.TURN_CW)
    wait("dial raises the brightness", lambda: labels[-1] == "20%" and writes()[-1] == f"{DESK}=true@20")
    dial_rows = dial.get_config_rows()
    dial_rows[-1].set_value(10)
    assert dial_deck.settings["dial_step"] == 10
    dial.event_callback(Input.Dial.Events.TURN_CCW)
    wait("dial lowers the brightness", lambda: writes()[-1] == f"{DESK}=true@10")
    dial.event_callback(Input.Dial.Events.DOWN)
    wait("dial press toggles", lambda: writes()[-1] == f"{DESK}=false" and labels[-1] == "")
    bridge("on")
    dial_rows[-2].set_selected(1)
    wait("dial shows the temperature", lambda: labels[-1].endswith("K") or labels[-1] == "")
    dial.event_callback(Input.Dial.Events.TURN_CCW)
    wait("dial makes the light warmer", lambda: "~" in writes()[-1] and labels[-1].endswith("K"))
    dial_rows[-2].set_selected(2)
    dial.event_callback(Input.Dial.Events.TURN_CW)
    wait("dial changes the color", lambda: "#" in writes()[-1] and labels[-1] == "")
    wait("dial shows the color", lambda: not isinstance(dial_drawn[-1], str))
    assert not dial_errors
    dial_deck.actions = []

    row.set_selected(action._row_ids.index(DESK))
    operation.set_selected(0)
    bridge("off")
    wait("back to the light", lambda: drawn[-1] == "light-off.png")

    bridge("drop")
    wait("unavailable while disconnected", lambda: drawn[-1] == "light-unavailable.png")
    wait("reconnected", lambda: drawn[-1] == "light-off.png")

    plugin.daemon._process.kill()
    wait("unavailable after a crash", lambda: drawn[-1] == "light-unavailable.png")
    wait("recovered with the saved key", lambda: drawn[-1] == "light-off.png")

    bridge("remove")
    wait("removed target", lambda: drawn[-1] == "light-unavailable.png" and row.get_subtitle())
    assert deck.settings["target"] == DESK, "target was replaced"
    assert not errors
    action.on_key_down()
    wait("error on the key", lambda: errors)

    deck.actions = []
    before = len(drawn)
    bridge("drop")
    wait("reconnected again", lambda: not plugin.hub.state["connected"])
    wait("detached action dropped", lambda: plugin.hub.state["connected"] and not list(plugin.hub._actions))
    assert len(drawn) == before

    settings._on_forget(None)
    wait("key deleted", lambda: plugin.keys.load(pin) is None)

    # The app calls on_uninstall and then deletes PATH, or its target if a link.
    assert os.path.islink(plugin.PATH), plugin.PATH
    plugin.on_uninstall()
    assert not os.path.islink(plugin.PATH), "uninstalling would delete the clone"
    assert os.listdir(plugin.PATH) == []
    assert (ROOT / "main.py").exists()
    print("ok: uninstalling keeps the clone")
    print("PASS")
finally:
    plugin.keys.delete(pin)
    plugin.daemon.stop()
    fake.kill()
