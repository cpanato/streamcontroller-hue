package hue

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// Event types sent by the Bridge.
const (
	EventAdd    = "add"
	EventUpdate = "update"
	EventDelete = "delete"
)

// Event is a batch of resource changes. Updates are partial.
type Event struct {
	Type      string
	Resources []Resource
}

// Stream subscribes to changes and blocks until the stream ends, which is
// always reported as an error. onOpen runs once the subscription is active and
// before any event is handled, so state read there cannot miss a change.
func (c *Client) Stream(ctx context.Context, onOpen func() error, handle func(Event)) error {
	resp, err := c.send(ctx, http.MethodGet, "/eventstream/clip/v2", "text/event-stream", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck // Nothing to do about a failed close.

	if resp.StatusCode != http.StatusOK {
		return statusError(resp.StatusCode, "")
	}
	if err := onOpen(); err != nil {
		return err
	}
	return readEvents(resp.Body, handle)
}

func readEvents(r io.Reader, handle func(Event)) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, maxBody)
	var data strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if value, ok := strings.CutPrefix(line, "data:"); ok {
			data.WriteString(strings.TrimPrefix(value, " "))
			data.WriteByte('\n')
			continue
		}
		if line != "" || data.Len() == 0 {
			continue // Comments, ids and keep-alives.
		}
		events, err := decodeEvents(data.String())
		if err != nil {
			return err
		}
		data.Reset()
		for _, event := range events {
			handle(event)
		}
	}
	if err := scanner.Err(); err != nil {
		return classify(err)
	}
	return classify(errors.New("event stream closed"))
}

func decodeEvents(data string) ([]Event, error) {
	var raw []struct {
		Type string            `json:"type"`
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return nil, Errorf(KindRejected, "decoding event: %w", err)
	}
	events := make([]Event, 0, len(raw))
	for _, item := range raw {
		resources, err := decodeResources(item.Data)
		if err != nil {
			return nil, Errorf(KindRejected, "%w", err)
		}
		if len(resources) > 0 {
			events = append(events, Event{Type: item.Type, Resources: resources})
		}
	}
	return events, nil
}
