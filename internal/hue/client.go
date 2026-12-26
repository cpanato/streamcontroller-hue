package hue

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

const (
	keyHeader      = "hue-application-key"
	requestTimeout = 5 * time.Second
	maxBody        = 16 << 20
)

// Credentials identify a paired Bridge.
type Credentials struct {
	// Address is an IP with an optional port.
	Address string `json:"address"`
	// Pin is the hex SHA-256 of the Bridge certificate.
	Pin string `json:"pin"`
	Key string `json:"key"`
}

// Info describes a Bridge before pairing.
type Info struct {
	Address  string `json:"address"`
	Pin      string `json:"pin"`
	Name     string `json:"name"`
	Model    string `json:"model"`
	BridgeID string `json:"bridge_id"`
	Software string `json:"software"`
	// Verified reports whether Signify issued the certificate to BridgeID.
	Verified bool `json:"verified"`
}

// Client talks to one paired Bridge.
type Client struct {
	base string
	key  string
	http *http.Client
}

// New returns a client for a paired Bridge.
func New(creds Credentials) (*Client, error) {
	host, err := normalizeAddress(creds.Address)
	if err != nil {
		return nil, err
	}
	if len(creds.Pin) != sha256.Size*2 || creds.Key == "" {
		return nil, Errorf(KindInvalid, "incomplete bridge credentials")
	}
	return newClient(host, creds.Key, func(certs []*x509.Certificate) error {
		if !strings.EqualFold(pinOf(certs[0]), creds.Pin) {
			return Errorf(KindCertificate, "bridge certificate changed")
		}
		return nil
	}), nil
}

func newClient(host, key string, verify func(certs []*x509.Certificate) error) *Client {
	return &Client{
		base: "https://" + host,
		key:  key,
		http: &http.Client{
			// A redirect would carry the key header to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{
				DialContext: (&net.Dialer{
					Timeout: requestTimeout,
					// Detects a Bridge that vanished while the event stream was idle.
					KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 15 * time.Second, Interval: 5 * time.Second, Count: 3},
				}).DialContext,
				TLSHandshakeTimeout:   requestTimeout,
				ResponseHeaderTimeout: 10 * time.Second,
				IdleConnTimeout:       30 * time.Second,
				TLSClientConfig: &tls.Config{
					MinVersion: tls.VersionTLS12,
					// The certificate is authenticated by its pin in VerifyConnection.
					InsecureSkipVerify: true,
					VerifyConnection: func(state tls.ConnectionState) error {
						return verify(state.PeerCertificates)
					},
				},
			},
		},
	}
}

// Close releases idle connections.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// normalizeAddress restricts targets to the local network and adds the port.
func normalizeAddress(address string) (string, error) {
	address = strings.TrimSpace(address)
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		ip, ipErr := netip.ParseAddr(address)
		if ipErr != nil {
			return "", Errorf(KindInvalid, "%q is not an IP address", address)
		}
		target = netip.AddrPortFrom(ip, 443)
	}
	if ip := target.Addr(); !ip.IsPrivate() && !ip.IsLoopback() {
		return "", Errorf(KindInvalid, "%q is not a private address", address)
	}
	return target.String(), nil
}

// Probe reads the identity of a Bridge without sending any secret.
func Probe(ctx context.Context, address string) (Info, error) {
	host, err := normalizeAddress(address)
	if err != nil {
		return Info{}, err
	}
	info := Info{Address: strings.TrimSpace(address)}
	var chain []*x509.Certificate
	c := newClient(host, "", func(certs []*x509.Certificate) error {
		chain = certs
		info.Pin = pinOf(certs[0])
		return nil
	})
	defer c.Close()

	body, err := c.do(ctx, http.MethodGet, "/api/config", nil)
	if err != nil {
		return Info{}, err
	}
	var config struct {
		Name     string `json:"name"`
		Model    string `json:"modelid"`
		BridgeID string `json:"bridgeid"`
		Software string `json:"swversion"`
	}
	if err := json.Unmarshal(body, &config); err != nil || config.BridgeID == "" {
		return Info{}, Errorf(KindRejected, "%s does not answer like a Hue Bridge", info.Address)
	}
	info.Name, info.Model, info.BridgeID, info.Software = config.Name, config.Model, config.BridgeID, config.Software
	info.Verified = verifyIssuer(chain, signifyRoots(), info.BridgeID) == nil
	return info, nil
}

// Pair registers an application key. The Bridge button must have been pressed
// shortly before, and the certificate must still match pin.
func Pair(ctx context.Context, address, pin string) (Credentials, error) {
	c, err := New(Credentials{Address: address, Pin: pin, Key: "unpaired"})
	if err != nil {
		return Credentials{}, err
	}
	defer c.Close()
	c.key = ""

	body, err := c.do(ctx, http.MethodPost, "/api", map[string]string{"devicetype": "streamcontroller_hue#linux"})
	if err != nil {
		return Credentials{}, err
	}
	var results []struct {
		Success *struct {
			Username string `json:"username"`
		} `json:"success"`
		Error *struct {
			Type        int    `json:"type"`
			Description string `json:"description"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &results); err != nil || len(results) == 0 {
		return Credentials{}, Errorf(KindRejected, "unexpected pairing answer")
	}
	if failure := results[0].Error; failure != nil {
		const linkButtonNotPressed = 101
		if failure.Type == linkButtonNotPressed {
			return Credentials{}, Errorf(KindLinkButton, "%s", failure.Description)
		}
		return Credentials{}, Errorf(KindRejected, "%s", failure.Description)
	}
	if results[0].Success == nil || results[0].Success.Username == "" {
		return Credentials{}, Errorf(KindRejected, "pairing answer has no key")
	}
	return Credentials{Address: strings.TrimSpace(address), Pin: pin, Key: results[0].Success.Username}, nil
}

// Resources returns the inventory.
func (c *Client) Resources(ctx context.Context) ([]Resource, error) {
	return c.resource(ctx, http.MethodGet, "", nil)
}

// Get returns one resource.
func (c *Client) Get(ctx context.Context, rtype, id string) (Resource, error) {
	resources, err := c.resource(ctx, http.MethodGet, resourcePath(rtype, id), nil)
	if err != nil {
		return Resource{}, err
	}
	if len(resources) == 0 {
		return Resource{}, Errorf(KindNotFound, "%s %s", rtype, id)
	}
	return resources[0], nil
}

// Change is an explicit state to write to a light or grouped light.
type Change struct {
	On      On       `json:"on"`
	Dimming *Dimming `json:"dimming,omitempty"`
	// Color and ColorTemperature exclude each other.
	Color            *Color            `json:"color,omitempty"`
	ColorTemperature *ColorTemperature `json:"color_temperature,omitempty"`
}

// Set writes an explicit state.
func (c *Client) Set(ctx context.Context, rtype, id string, change Change) error {
	_, err := c.resource(ctx, http.MethodPut, resourcePath(rtype, id), change)
	return err
}

// Recall activates a scene.
func (c *Client) Recall(ctx context.Context, id string) error {
	_, err := c.resource(ctx, http.MethodPut, resourcePath(TypeScene, id), map[string]map[string]string{"recall": {"action": "active"}})
	return err
}

func resourcePath(rtype, id string) string {
	return "/" + url.PathEscape(rtype) + "/" + url.PathEscape(id)
}

func (c *Client) resource(ctx context.Context, method, path string, body any) ([]Resource, error) {
	raw, err := c.do(ctx, method, "/clip/v2/resource"+path, body)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Errors []struct {
			Description string `json:"description"`
		} `json:"errors"`
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, Errorf(KindRejected, "decoding answer: %w", err)
	}
	if len(envelope.Errors) > 0 {
		return nil, Errorf(KindRejected, "%s", envelope.Errors[0].Description)
	}
	if method != http.MethodGet {
		return nil, nil // Writes answer with references, not resources.
	}
	resources, err := decodeResources(envelope.Data)
	if err != nil {
		return nil, Errorf(KindRejected, "%w", err)
	}
	return resources, nil
}

func (c *Client) do(ctx context.Context, method, path string, body any) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encoding request: %w", err)
		}
		payload = bytes.NewReader(encoded)
	}
	resp, err := c.send(ctx, method, path, "application/json", payload)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // Nothing to do about a failed close.

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, classify(err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, statusError(resp.StatusCode, errorDetail(data))
	}
	return data, nil
}

func (c *Client) send(ctx context.Context, method, path, accept string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, fmt.Errorf("building request: %w", err)
	}
	req.Header.Set("Accept", accept)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.key != "" {
		req.Header.Set(keyHeader, c.key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// url.Error repeats the method and URL, which only adds noise.
		if wrapped, ok := errors.AsType[*url.Error](err); ok && !wrapped.Timeout() {
			err = wrapped.Err
		}
		return nil, classify(err)
	}
	return resp, nil
}

func errorDetail(body []byte) string {
	var envelope struct {
		Errors []struct {
			Description string `json:"description"`
		} `json:"errors"`
	}
	if json.Unmarshal(body, &envelope) != nil || len(envelope.Errors) == 0 {
		return ""
	}
	return envelope.Errors[0].Description
}
