# Philips Hue for StreamController

Controls Philips Hue from a Stream Deck on Linux, over the local network. It needs
StreamController 1.5 and a Hue Bridge with API v2.

- **Light, room or zone** toggles, turns on, turns off, or sets a fixed brightness,
  temperature or color. A key that sets a color shows it, also while the light is off.
  The key shows whether the target is on, off or unavailable, and follows changes
  made in the Hue app. A room or zone counts as on while any of its lights is on.
  On a Stream Deck +, turning a dial changes the brightness, the temperature or the
  color, and pressing it runs the chosen operation.
- **Scene** activates a scene and confirms it for a second. It does not show
  whether the scene is still active, because any later change replaces it.

Toggling a room that has only some lights on turns all of them off. Pressing it
again turns all of them on, so the earlier mix is lost. Smart plugs count as
lights, also within a room or zone, and turning one off cuts the power of whatever
is connected to it.

Turning the brightness down stops at 1%, and turning it up lights a target that was
off. A dial does not change the temperature or color of a target that is off.
Clockwise, whites get cooler and colors go around the color wheel at full
saturation. A room or zone starts from what its lights show.

## How it works

StreamController loads plugins in Python, so `main.py` and `huedeck/` register
the actions, draw the keys and store the application key. Everything about Hue
lives in `hue-deckd`, a static Go binary that the plugin starts once and talks to
in JSON lines over stdin and stdout. See `internal/daemon/doc.go` for the
protocol.

## Install

You need the [StreamController Flatpak](https://flathub.org/apps/com.core447.StreamController).
The plugin is not in the official store, but the app can install it from this
repository and keep it up to date:

1. In StreamController, choose **Open Settings** in the menu and go to **Store**.
2. Turn on **Custom Plugins**, choose **+** and enter:
   - **Repository URL**: `https://github.com/cpanato/streamcontroller-hue`
   - **Branch**: `store`
3. Open the store of the app and install **Philips Hue**. The app shows a warning
   for every plugin that was added this way.

Then [pair the Bridge](#pair-the-bridge).

### Install a release archive

The archives of a release are signed and do not update themselves.

1. Download the archive for your computer from the
   [latest release](https://github.com/cpanato/streamcontroller-hue/releases/latest):
   `linux_amd64` for Intel and AMD, `linux_arm64` for ARM.
2. Extract it into the plugins of StreamController:

   ```sh
   plugins=~/.var/app/com.core447.StreamController/data/plugins
   mkdir -p "$plugins"
   tar -xzf streamcontroller-hue_*_linux_amd64.tar.gz -C "$plugins"
   ```

3. Quit StreamController from its tray icon and open it again. Closing the window
   is not enough, because the app keeps running in the background.

To check that an archive was built by this repository, download its
`.sigstore.json` file too and use [cosign](https://docs.sigstore.dev/cosign/):

```sh
version=0.1.1
archive=streamcontroller-hue_${version}_linux_amd64.tar.gz
cosign verify-blob "$archive" --bundle "$archive.sigstore.json" \
  --certificate-identity "https://github.com/cpanato/streamcontroller-hue/.github/workflows/release.yaml@refs/tags/v$version" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

`gh attestation verify ARCHIVE --repo cpanato/streamcontroller-hue` checks the
build provenance.

### Pair the Bridge

1. Find the IP address of the Bridge in the Hue app.
2. In StreamController, choose **Open Settings** in the menu, go to **Plugins** and
   choose **Open Settings** next to **Philips Hue**.
3. Enter the address and choose **Connect**. The status shows the model and the
   ID of the Bridge, and warns you if its certificate is not signed by Signify,
   the maker of Hue.
4. Press the round button on the Bridge and choose **Pair** within 30 seconds. The
   status changes to **Connected**.

### Add a key or dial

Select a key or dial, add one of the **Philips Hue** actions and choose its target.

### Update

If you installed from the app, new versions arrive when it starts, unless you
turned off **Auto-update assets** in the **Store** settings.

If you installed an archive, extract the new one over the old one, then quit
StreamController from its tray icon and open it again.

The keys and the pairing are kept in both cases.

### Install from source

This needs Git, Make and Go 1.26 or newer. If the plugin is already installed,
delete the folder `io_github_cpanato_Hue` from the plugins first. Also remove it
from **Custom Plugins**, because the app cannot update a clone.

```sh
git clone https://github.com/cpanato/streamcontroller-hue.git
cd streamcontroller-hue
make install
```

This builds `bin/hue-deckd` and links the clone into the plugins, so keep the
folder. To update, run `git pull` and `make install`. To go back to an archive, run
`make uninstall` before extracting it, because the archive would otherwise be
extracted into your clone.

## Security

- When you pair, the plugin checks that Signify issued the certificate to the ID
  that the Bridge reports. Older Bridges may have a certificate without this
  signature, so the plugin warns you and lets you decide.
- Pairing pins the SHA-256 of the certificate. If the certificate changes, the
  plugin stops before sending the key.
- The key is stored in the keyring through libsecret, or in a file with mode
  0600 when the keyring is unavailable. Pages and exported profiles hold only
  the ID of the target.

## Remove

1. In the plugin settings, choose **Forget Bridge** to delete the key.
2. In the StreamController settings, choose the trash button next to **Philips
   Hue**. If you installed from source, your clone is kept.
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

### Release

1. Set `version` in `manifest.json` in a pull request and merge it.
2. Tag that commit on `main` with the same version, such as `v0.1.0`, and push the
   tag.

The release workflow creates a draft, checks the uploaded archives and only then
publishes it. Published releases are immutable: a mistake needs a new version. If
the workflow fails, the draft stays unpublished.

After publishing, it also commits the same files to the `store` branch, with the
binaries for both architectures. StreamController installs plugins from a branch or
commit, not from releases, so everyone who added this repository to **Custom
Plugins** gets the new version from there. Pre-releases skip this step.
