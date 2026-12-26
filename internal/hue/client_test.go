package hue_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
	"github.com/cpanato/streamcontroller-hue/internal/huetest"
)

func newBridge(t *testing.T) *huetest.Bridge {
	t.Helper()
	b := huetest.New()
	t.Cleanup(b.Close)
	return b
}

func newClient(t *testing.T, creds hue.Credentials) *hue.Client {
	t.Helper()
	c, err := hue.New(creds)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestPairing(t *testing.T) {
	b := newBridge(t)
	info, err := hue.Probe(t.Context(), b.Address())
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if info.Pin != b.Pin() || info.Model != "BSB002" {
		t.Errorf("info: got = %+v, want pin %s", info, b.Pin())
	}
	if info.Verified {
		t.Error("the certificate of the simulated Bridge must not be verified")
	}

	if _, err := hue.Pair(t.Context(), b.Address(), info.Pin); hue.KindOf(err) != hue.KindLinkButton {
		t.Errorf("denied pairing: got = %v, want kind %q", err, hue.KindLinkButton)
	}
	b.PressLink()
	creds, err := hue.Pair(t.Context(), b.Address(), info.Pin)
	if err != nil {
		t.Fatalf("Pair: %v", err)
	}
	if want := (hue.Credentials{Address: b.Address(), Pin: b.Pin(), Key: huetest.Key}); creds != want {
		t.Errorf("credentials: got = %+v, want = %+v", creds, want)
	}
}

func TestChangedCertificateNeverReceivesKey(t *testing.T) {
	b := newBridge(t)
	c := newClient(t, hue.Credentials{Address: b.Address(), Pin: strings.Repeat("0", 64), Key: huetest.Key})
	if _, err := c.Resources(t.Context()); hue.KindOf(err) != hue.KindCertificate {
		t.Errorf("kind: got = %v, want = %q", err, hue.KindCertificate)
	}
	if keys := b.Keys(); len(keys) != 0 {
		t.Errorf("keys received: got = %d, want = 0", len(keys))
	}
}

func TestErrorKinds(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		want   hue.Kind
	}{
		{"forbidden", http.StatusForbidden, hue.KindAuth},
		{"missing resource", http.StatusNotFound, hue.KindNotFound},
		{"too many requests", http.StatusTooManyRequests, hue.KindRateLimited},
		{"server error", http.StatusInternalServerError, hue.KindRejected},
		{"errors in a 200 answer", http.StatusMultiStatus, hue.KindRejected},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := newBridge(t)
			c := newClient(t, hue.Credentials{Address: b.Address(), Pin: b.Pin(), Key: huetest.Key})
			b.FailNext(http.MethodPut, tt.status)
			if err := c.Set(t.Context(), hue.TypeLight, huetest.DeskLight, hue.Change{On: hue.On{On: true}}); hue.KindOf(err) != tt.want {
				t.Errorf("kind: got = %v, want = %q", err, tt.want)
			}
		})
	}

	t.Run("bridge offline", func(t *testing.T) {
		b := huetest.New()
		c := newClient(t, hue.Credentials{Address: b.Address(), Pin: b.Pin(), Key: huetest.Key})
		b.Close()
		if _, err := c.Resources(t.Context()); hue.KindOf(err) != hue.KindUnreachable {
			t.Errorf("kind: got = %v, want = %q", err, hue.KindUnreachable)
		}
	})
}

func TestResourcesIgnoresUnknownTypes(t *testing.T) {
	b := newBridge(t)
	resources, err := newClient(t, hue.Credentials{Address: b.Address(), Pin: b.Pin(), Key: huetest.Key}).Resources(t.Context())
	if err != nil {
		t.Fatalf("Resources: %v", err)
	}
	if slices.ContainsFunc(resources, func(r hue.Resource) bool { return r.Type == "motion" }) {
		t.Error("motion sensor was decoded")
	}
}

func TestAddressValidation(t *testing.T) {
	for _, address := range []string{"", "bridge.local", "8.8.8.8", "203.0.113.9:443"} {
		t.Run(address, func(t *testing.T) {
			if _, err := hue.Probe(t.Context(), address); hue.KindOf(err) != hue.KindInvalid {
				t.Errorf("kind: got = %v, want = %q", err, hue.KindInvalid)
			}
		})
	}
}
