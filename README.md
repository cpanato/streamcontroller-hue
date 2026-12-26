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
again turns all of them on, so the earlier mix is lost. Smart plugs are listed as
lights, and turning one off cuts the power of whatever is connected to it.

## How it works

StreamController loads plugins in Python, so `main.py` and `huedeck/` register
the action, draw the keys and store the application key. Everything about Hue
lives in `hue-deckd`, a static Go binary that the plugin starts once and talks to
in JSON lines over stdin and stdout. See `internal/daemon/doc.go` for the
protocol.

## Install

Building needs Go 1.26 or newer.

```sh
make install
```

This builds `bin/hue-deckd` and links this directory into the plugins of the
StreamController Flatpak. Restart StreamController, open the plugin settings,
enter the IP address of the Bridge and follow the instructions. Then add
one of the actions above to a key and choose its target.

## Security

- The first connection trusts the certificate it sees and pins its SHA-256. If
  the certificate changes, the plugin stops before sending the key. Compare the
  address with the one in the Hue app when you pair.
- The key is stored in the keyring through libsecret, or in a file with mode
  0600 when the keyring is unavailable. Pages and exported profiles hold only
  the ID of the target.

## Remove

1. In the plugin settings, choose **Forget Bridge** to delete the key.
2. Run `make uninstall` and restart StreamController.
3. Revoke the authorization named `streamcontroller_hue` in your Hue account.
   Forgetting the Bridge does not do this.

## Terminal

Run `bin/hue-deckd` without arguments to list the commands, which work without
StreamController. They use `~/.config/hue-deck/bridge.json`, the same file as `hue-deck.py`.

## Development

- `make test` runs the Go and Python tests against a simulated Bridge.
- `make smoke` runs the Python tests and then the plugin with the real StreamController classes
  inside the Flatpak, without a deck.
- `make lint` runs golangci-lint and ruff. CI runs the tests and the linters.
