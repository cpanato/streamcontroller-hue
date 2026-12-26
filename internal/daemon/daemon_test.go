package daemon_test

import (
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/cpanato/streamcontroller-hue/internal/daemon"
	"github.com/cpanato/streamcontroller-hue/internal/hue"
	"github.com/cpanato/streamcontroller-hue/internal/huetest"
	"github.com/cpanato/streamcontroller-hue/internal/session"
)

type message struct {
	Event    string          `json:"event"`
	Protocol int             `json:"protocol"`
	ID       int             `json:"id"`
	Result   json.RawMessage `json:"result"`
	State    session.State   `json:"state"`
	Error    *struct {
		Kind hue.Kind `json:"kind"`
	} `json:"error"`
}

type peer struct {
	t   *testing.T
	in  *io.PipeWriter
	out chan message
}

func serve(t *testing.T) *peer {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- daemon.Serve(t.Context(), inR, outW)
		_ = outW.Close()
	}()
	p := &peer{t: t, in: inW, out: make(chan message, 100)}
	go func() {
		defer close(p.out)
		decoder := json.NewDecoder(outR)
		for {
			var m message
			if decoder.Decode(&m) != nil {
				return
			}
			p.out <- m
		}
	}()
	t.Cleanup(func() {
		_ = inW.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("Serve did not stop when its input ended")
		}
	})
	return p
}

func (p *peer) send(id int, method string, params any) {
	p.t.Helper()
	if err := json.NewEncoder(p.in).Encode(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		p.t.Fatalf("send: %v", err)
	}
}

func (p *peer) until(ok func(message) bool) message {
	p.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case m, open := <-p.out:
			if !open {
				p.t.Fatal("daemon closed its output")
			}
			if ok(m) {
				return m
			}
		case <-timeout:
			p.t.Fatal("timed out waiting for a message")
		}
	}
}

func answerTo(id int) func(message) bool { return func(m message) bool { return m.ID == id } }

func TestPairConfigureAndToggle(t *testing.T) {
	bridge := huetest.New()
	defer bridge.Close()
	p := serve(t)
	if hello := p.until(func(m message) bool { return m.Event == "hello" }); hello.Protocol != 3 {
		t.Errorf("protocol: got = %d, want = 3", hello.Protocol)
	}

	pair := map[string]string{"address": bridge.Address(), "pin": bridge.Pin()}
	p.send(1, "pair", pair)
	if got := p.until(answerTo(1)); got.Error == nil || got.Error.Kind != hue.KindLinkButton {
		t.Errorf("denied pairing: got = %+v, want kind %q", got.Error, hue.KindLinkButton)
	}
	bridge.PressLink()
	p.send(2, "pair", pair)
	creds := p.until(answerTo(2)).Result

	p.send(3, "configure", map[string]any{"bridge": creds})
	p.until(func(m message) bool { return m.State.Connected })
	p.send(4, "run", map[string]string{"operation": "toggle", "type": "light", "id": huetest.DeskLight})
	if got := p.until(answerTo(4)); got.Error != nil {
		t.Errorf("run: got = %+v, want no error", got.Error)
	}
	if got := bridge.Writes(); len(got) != 1 {
		t.Errorf("writes: got = %v, want one", got)
	}

	p.send(5, "configure", map[string]any{"bridge": nil})
	p.until(func(m message) bool { return m.Event == "state" && !m.State.Connected })
}

func TestRejectedRequests(t *testing.T) {
	for _, tt := range []struct {
		name   string
		method string
		params any
		want   hue.Kind
	}{
		{"unknown method", "explode", nil, hue.KindInvalid},
		{"no bridge", "run", map[string]string{"operation": "toggle", "type": "light", "id": "x"}, hue.KindAuth},
		{"bad credentials", "configure", map[string]any{"bridge": map[string]string{"address": "10.0.0.1"}}, hue.KindInvalid},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := serve(t)
			p.send(7, tt.method, tt.params)
			if got := p.until(answerTo(7)); got.Error == nil || got.Error.Kind != tt.want {
				t.Errorf("error: got = %+v, want kind %q", got.Error, tt.want)
			}
		})
	}
}
