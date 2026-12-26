// Command hue-deckd drives a Philips Hue Bridge for the StreamController plugin
// and offers the same operations on the terminal.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/cpanato/streamcontroller-hue/internal/daemon"
	"github.com/cpanato/streamcontroller-hue/internal/hue"
	"github.com/cpanato/streamcontroller-hue/internal/session"
)

const usage = `usage:
  hue-deckd serve            speak the plugin protocol on stdin and stdout
  hue-deckd pair ADDRESS     authorize a Bridge and save it for the terminal
  hue-deckd list             list lights
  hue-deckd toggle ID        toggle a light`

// savedBridge is the hue-deck.py configuration format.
type savedBridge struct {
	IP  string `json:"ip"`
	Pin string `json:"pin"`
	Key string `json:"key"`
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))

	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "hue-deckd:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	switch {
	case len(args) == 1 && args[0] == "serve":
		return daemon.Serve(ctx, os.Stdin, os.Stdout)
	case len(args) == 2 && args[0] == "pair":
		return pair(ctx, args[1])
	case len(args) == 1 && args[0] == "list":
		return withClient(func(c *hue.Client) error { return list(ctx, c) })
	case len(args) == 2 && args[0] == "toggle":
		return withClient(func(c *hue.Client) error {
			on, err := session.Toggle(ctx, c, hue.TypeLight, args[1])
			if err != nil {
				return err
			}
			fmt.Printf("on=%t\n", on)
			return nil
		})
	default:
		return errors.New(usage)
	}
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locating configuration: %w", err)
	}
	return filepath.Join(dir, "hue-deck", "bridge.json"), nil
}

func withClient(use func(*hue.Client) error) error {
	path, err := configPath()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("reading the paired bridge, run pair first: %w", err)
	}
	var saved savedBridge
	if err := json.Unmarshal(data, &saved); err != nil {
		return fmt.Errorf("decoding %s: %w", path, err)
	}
	client, err := hue.New(hue.Credentials{Address: saved.IP, Pin: saved.Pin, Key: saved.Key})
	if err != nil {
		return err
	}
	defer client.Close()
	return use(client)
}

func list(ctx context.Context, client *hue.Client) error {
	resources, err := client.Resources(ctx)
	if err != nil {
		return err
	}
	for _, light := range session.Lights(resources) {
		fmt.Printf("%s  %-5s %s (%s)\n", light.ID, light.Status(), light.Name, light.Room)
	}
	return nil
}

func pair(ctx context.Context, address string) error {
	path, err := configPath()
	if err != nil {
		return err
	}
	info, err := hue.Probe(ctx, address)
	if err != nil {
		return err
	}
	fmt.Printf("%s, model %s, id %s, software %s\ncertificate SHA-256 %s\nPress the button on the Bridge, then Enter. Ctrl+D cancels. ",
		info.Name, info.Model, info.BridgeID, info.Software, info.Pin)
	if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
		return errors.New("canceled")
	}
	creds, err := hue.Pair(ctx, address, info.Pin)
	if err != nil {
		return err
	}
	data, err := json.Marshal(savedBridge{IP: creds.Address, Pin: creds.Pin, Key: creds.Key})
	if err != nil {
		return fmt.Errorf("encoding configuration: %w", err)
	}
	return save(path, data)
}

// save replaces path atomically. os.CreateTemp creates the file with mode 0600.
func save(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating configuration directory: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), "bridge-*")
	if err != nil {
		return fmt.Errorf("creating configuration: %w", err)
	}
	defer os.Remove(f.Name()) //nolint:errcheck // Already renamed on success.
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("writing configuration: %w", err)
	}
	return os.Rename(f.Name(), path)
}
