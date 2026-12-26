# Philips Hue for StreamController

Toggles Philips Hue lights from a Stream Deck on Linux, over the local network.
Each key shows whether its light is on, off or unavailable, and follows changes
made in the Hue app.

It needs StreamController 1.5 and a Hue Bridge with API v2. Only single lights
are supported so far.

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
**Toggle light** to a key and choose a light.

## Security

- The first connection trusts the certificate it sees and pins its SHA-256. If
  the certificate changes, the plugin stops before sending the key. Compare the
  address with the one in the Hue app when you pair.
- The key is stored in the keyring through libsecret, or in a file with mode
  0600 when the keyring is unavailable. Pages and exported profiles hold only
  the ID of the light.

## Remove

1. In the plugin settings, choose **Forget Bridge** to delete the key.
2. Run `make uninstall` and restart StreamController.
3. Revoke the authorization named `streamcontroller_hue` in your Hue account.
   Forgetting the Bridge does not do this.

## Terminal

`hue-deckd pair ADDRESS`, `list` and `toggle ID` work without StreamController.
They use `~/.config/hue-deck/bridge.json`, the same file as `hue-deck.py`.

## Development

- `make test` runs the Go and Python tests against a simulated Bridge.
- `make smoke` also runs the plugin with the real StreamController classes
  inside the Flatpak, without a deck.
- `make lint` runs golangci-lint and ruff.
