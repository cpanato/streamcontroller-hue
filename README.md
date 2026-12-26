# Philips Hue for StreamController

Controls Philips Hue from a Stream Deck on Linux, over the local network. It needs
StreamController 1.5 and a Hue Bridge with API v2.

- **Light, room or zone** toggles, turns on, turns off or sets a fixed brightness.
  The key shows whether the target is on, off or unavailable, and follows changes
  made in the Hue app. A room or zone counts as on while any of its lights is on.
  On a Stream Deck +, turning a dial changes the brightness and pressing it runs
  the chosen operation. Turning down stops at 1%, and turning up lights a target
  that was off.
- **Scene** activates a scene and confirms it for a second. It does not show
  whether the scene is still active, because any later change replaces it.

Toggling a room that has only some lights on turns all of them off. Pressing it
again turns all of them on, so the earlier mix is lost. Smart plugs count as
lights, also within a room or zone, and turning one off cuts the power of whatever
is connected to it.

## How it works

StreamController loads plugins in Python, so `main.py` and `huedeck/` register
the actions, draw the keys and store the application key. Everything about Hue
lives in `hue-deckd`, a static Go binary that the plugin starts once and talks to
in JSON lines over stdin and stdout. See `internal/daemon/doc.go` for the
protocol.

## Install

You need the [StreamController Flatpak](https://flathub.org/apps/com.core447.StreamController),
Git, Make and Go 1.26 or newer.

1. Clone the repository into a folder that you will keep, because the plugin runs
   from it:

   ```sh
   git clone https://github.com/cpanato/streamcontroller-hue.git
   cd streamcontroller-hue
   make install
   ```

   This builds `bin/hue-deckd` and links the folder into the plugins of
   StreamController.

2. Quit StreamController from its tray icon and open it again. Closing the window
   is not enough, because the app keeps running in the background.

### Pair the Bridge

1. Find the IP address of the Bridge in the Hue app.
2. In StreamController, choose **Open Settings** in the menu, go to **Plugins** and
   choose **Open Settings** next to **Philips Hue**.
3. Enter the address and choose **Connect**. The status shows the model and the
   certificate of the Bridge.
4. Press the round button on the Bridge and choose **Pair** within 30 seconds. The
   status changes to **Connected**.

### Add a key or dial

Select a key or dial, add one of the **Philips Hue** actions and choose its target.

### Update

```sh
git pull
make install
```

Then quit StreamController from its tray icon and open it again. The keys and the
pairing are kept.

## Security

- The first connection trusts the certificate it sees and pins its SHA-256. If
  the certificate changes, the plugin stops before sending the key. Compare the
  address with the one in the Hue app when you pair.
- The key is stored in the keyring through libsecret, or in a file with mode
  0600 when the keyring is unavailable. Pages and exported profiles hold only
  the ID of the target.

## Remove

1. In the plugin settings, choose **Forget Bridge** to delete the key.
2. Run `make uninstall`, then quit StreamController from its tray icon and open it
   again. The trash button in the plugin settings also works. Both keep your clone.
3. Revoke the authorization named `streamcontroller_hue` in your Hue account.
   Forgetting the Bridge does not do this.

## Terminal

Run `bin/hue-deckd` without arguments to list the commands, which work without
StreamController. They need their own pairing, with `bin/hue-deckd pair ADDRESS`,
which saves the key in `~/.config/hue-deck/bridge.json` with mode 0600.

## Development

The Python tests and linter need [uv](https://docs.astral.sh/uv/).

- `make test` runs the Go and Python tests against a simulated Bridge.
- `make smoke` runs the Python tests and then the plugin with the real
  StreamController classes inside the Flatpak, without a deck.
- `make lint` runs golangci-lint and ruff. CI runs the tests and the linters.
