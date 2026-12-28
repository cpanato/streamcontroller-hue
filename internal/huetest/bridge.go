package huetest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"time"
)

// Synthetic identifiers served by the Bridge.
const (
	Key       = "synthetic-key"
	DeskLight = "11111111-1111-4111-8111-111111111111"
	// ShelfLight has the same name as DeskLight, in another room, and is a smart plug.
	ShelfLight = "22222222-2222-4222-8222-222222222222"
	// OfficeGroup and AllGroup are the grouped lights of a room and a zone.
	OfficeGroup = "eeeeeeee-1111-4111-8111-111111111111"
	AllGroup    = "eeeeeeee-2222-4222-8222-222222222222"
	OfficeScene = "dddddddd-1111-4111-8111-111111111111"

	office       = "cccccccc-1111-4111-8111-111111111111"
	deskDevice   = "aaaaaaaa-1111-4111-8111-111111111111"
	shelfDevice  = "aaaaaaaa-2222-4222-8222-222222222222"
	connectivity = "bbbbbbbb-1111-4111-8111-111111111111"
)

type object = map[string]any

// Bridge is a simulated Hue Bridge served over TLS on the loopback interface.
type Bridge struct {
	server *httptest.Server

	mu          sync.Mutex
	resources   []object
	linkPressed bool
	fail        map[string][]int
	delay       time.Duration
	writes      []string
	streams     map[chan string]struct{}
	keys        []string
}

// New starts a Bridge. Call Close when done.
func New() *Bridge {
	shelf := light(ShelfLight, "Lamp", shelfDevice)
	delete(shelf, "dimming")
	shelf["metadata"] = object{"name": "Lamp", "archetype": "plug"}
	// DeskLight supports colors, but not the warmest whites.
	desk := light(DeskLight, "Lamp", deskDevice)
	desk["color"] = object{"xy": object{"x": 0.4585, "y": 0.4103}, "gamut_type": "C"}
	desk["color_temperature"] = object{"mirek": 366, "mirek_valid": true, "mirek_schema": object{"mirek_minimum": 153, "mirek_maximum": 454}}
	b := &Bridge{
		fail:    make(map[string][]int),
		streams: make(map[chan string]struct{}),
		resources: []object{
			desk,
			shelf,
			{"id": connectivity, "type": "zigbee_connectivity", "owner": ref(deskDevice, "device"), "status": "connected"},
			{"id": office, "type": "room", "metadata": object{"name": "Office"}, "children": []object{ref(deskDevice, "device")}, "services": []object{ref(OfficeGroup, "grouped_light")}},
			{"id": "cccccccc-2222-4222-8222-222222222222", "type": "room", "metadata": object{"name": "Bedroom"}, "children": []object{ref(shelfDevice, "device")}},
			{"id": "cccccccc-3333-4333-8333-333333333333", "type": "zone", "metadata": object{"name": "All"}, "children": []object{ref(DeskLight, "light"), ref(ShelfLight, "light")}, "services": []object{ref(AllGroup, "grouped_light")}},
			{"id": OfficeGroup, "type": "grouped_light", "on": object{"on": false}, "dimming": object{"brightness": 50.0}, "color": object{}, "color_temperature": object{}},
			{"id": AllGroup, "type": "grouped_light", "on": object{"on": false}, "dimming": object{"brightness": 50.0}, "color": object{}, "color_temperature": object{}},
			// Real scenes have an object as status.
			{"id": OfficeScene, "type": "scene", "metadata": object{"name": "Focus"}, "group": ref(office, "room"), "status": object{"active": "inactive"}},
			// An unknown type that reuses a known field with another shape.
			{"id": "ffffffff-1111-4111-8111-111111111111", "type": "motion", "on": true},
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/config", b.config)
	mux.HandleFunc("POST /api", b.pair)
	mux.HandleFunc("GET /clip/v2/resource", b.authorized(b.list))
	mux.HandleFunc("GET /clip/v2/resource/{type}/{id}", b.authorized(b.get))
	mux.HandleFunc("PUT /clip/v2/resource/{type}/{id}", b.authorized(b.put))
	mux.HandleFunc("GET /eventstream/clip/v2", b.authorized(b.events))
	b.server = httptest.NewUnstartedServer(mux)
	b.server.StartTLS()
	return b
}

func light(id, name, device string) object {
	return object{"id": id, "type": "light", "metadata": object{"name": name}, "owner": ref(device, "device"), "on": object{"on": false}, "dimming": object{"brightness": 50.0}}
}

func ref(id, rtype string) object { return object{"rid": id, "rtype": rtype} }

// Close stops the Bridge.
func (b *Bridge) Close() {
	b.DropStreams()
	b.server.CloseClientConnections()
	b.server.Close()
}

// Address returns the host and port.
func (b *Bridge) Address() string { return b.server.Listener.Addr().String() }

// Pin returns the hex SHA-256 of the certificate.
func (b *Bridge) Pin() string {
	sum := sha256.Sum256(b.server.Certificate().Raw)
	return hex.EncodeToString(sum[:])
}

// PressLink simulates the physical button.
func (b *Bridge) PressLink() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.linkPressed = true
}

// FailNext answers the next request using method with each status in turn.
func (b *Bridge) FailNext(method string, statuses ...int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fail[method] = append(b.fail[method], statuses...)
}

// DelayWrites applies writes immediately but holds their answers for d.
func (b *Bridge) DelayWrites(d time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.delay = d
}

// Writes returns the accepted writes as "id=state", followed by "@brightness",
// "~mirek" or "#x,y" if set.
func (b *Bridge) Writes() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.writes)
}

// Keys returns the application keys received, in order.
func (b *Bridge) Keys() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.keys)
}

// Streams returns the number of open event streams.
func (b *Bridge) Streams() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.streams)
}

// SetLight changes a light as another app would and emits a partial update.
func (b *Bridge) SetLight(id string, on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.setOn(id, on)
}

// SetReachable changes the connectivity of DeskLight.
func (b *Bridge) SetReachable(reachable bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	status := "connectivity_issue"
	if reachable {
		status = "connected"
	}
	b.find("zigbee_connectivity", connectivity)["status"] = status
	b.emit("update", object{"id": connectivity, "type": "zigbee_connectivity", "status": status})
}

// Remove deletes a light.
func (b *Bridge) Remove(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.resources = slices.DeleteFunc(b.resources, func(r object) bool { return r["id"] == id })
	b.emit("delete", object{"id": id, "type": "light"})
}

// DropStreams ends every open event stream.
func (b *Bridge) DropStreams() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for stream := range b.streams {
		close(stream)
		delete(b.streams, stream)
	}
}

// The helpers below require b.mu.

func (b *Bridge) find(rtype, id string) object {
	for _, r := range b.resources {
		if r["id"] == id && r["type"] == rtype {
			return r
		}
	}
	return nil
}

func (b *Bridge) setOn(id string, on bool) {
	for _, rtype := range []string{"light", "grouped_light"} {
		if r := b.find(rtype, id); r != nil {
			r["on"] = object{"on": on}
			b.emit("update", object{"id": id, "type": rtype, "on": object{"on": on}})
		}
	}
	for _, member := range members[id] {
		b.setOn(member, on)
	}
}

var members = map[string][]string{OfficeGroup: {DeskLight}, AllGroup: {DeskLight, ShelfLight}}

// paint sets the color or the temperature of a light, or of the lights of a group.
// Like the real Bridge, it does not report them for the group.
func (b *Bridge) paint(id string, color, temperature object) {
	for _, member := range append([]string{id}, members[id]...) {
		r := b.find("light", member)
		if r == nil || r["color"] == nil {
			continue
		}
		update := object{"id": member, "type": "light", "color_temperature": object{"mirek": nil, "mirek_valid": false}}
		if color != nil {
			update["color"] = color
			r["color"] = color
		} else {
			update["color_temperature"] = temperature
		}
		schema := r["color_temperature"].(object)["mirek_schema"]
		merged := object{"mirek_schema": schema}
		maps.Copy(merged, update["color_temperature"].(object))
		r["color_temperature"] = merged
		b.emit("update", update)
	}
}

func (b *Bridge) emit(kind string, data ...object) {
	payload, err := json.Marshal([]object{{"type": kind, "data": data}})
	if err != nil {
		panic(err)
	}
	for stream := range b.streams {
		stream <- string(payload)
	}
}

func (b *Bridge) config(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, object{"name": "Synthetic", "modelid": "BSB002", "bridgeid": "001788FFFE000000", "swversion": "1970000000"})
}

func (b *Bridge) pair(w http.ResponseWriter, _ *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.linkPressed {
		reply(w, http.StatusOK, []object{{"error": object{"type": 101, "description": "link button not pressed"}}})
		return
	}
	reply(w, http.StatusOK, []object{{"success": object{"username": Key}}})
}

func (b *Bridge) authorized(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("hue-application-key")
		b.mu.Lock()
		b.keys = append(b.keys, key)
		status := http.StatusOK
		if key != Key {
			status = http.StatusForbidden
		} else if queued := b.fail[r.Method]; len(queued) > 0 {
			status, b.fail[r.Method] = queued[0], queued[1:]
		}
		b.mu.Unlock()
		if status == http.StatusMultiStatus {
			// Also stands for the HTTP 200 answers that carry errors.
			reply(w, http.StatusOK, object{"errors": []object{{"description": "synthetic error"}}, "data": []object{}})
			return
		}
		if status != http.StatusOK {
			reply(w, status, object{"errors": []object{{"description": "synthetic failure"}}})
			return
		}
		next(w, r)
	}
}

func (b *Bridge) list(w http.ResponseWriter, _ *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	reply(w, http.StatusOK, object{"errors": []object{}, "data": b.resources})
}

func (b *Bridge) get(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	found := b.find(r.PathValue("type"), r.PathValue("id"))
	if found == nil {
		reply(w, http.StatusNotFound, object{"errors": []object{{"description": "Not Found"}}})
		return
	}
	reply(w, http.StatusOK, object{"errors": []object{}, "data": []object{found}})
}

func (b *Bridge) put(w http.ResponseWriter, r *http.Request) {
	var body struct {
		On struct {
			On bool `json:"on"`
		} `json:"on"`
		Dimming *struct {
			Brightness float64 `json:"brightness"`
		} `json:"dimming"`
		Color *struct {
			XY struct {
				X float64 `json:"x"`
				Y float64 `json:"y"`
			} `json:"xy"`
		} `json:"color"`
		ColorTemperature *struct {
			Mirek int `json:"mirek"`
		} `json:"color_temperature"`
		Recall *struct {
			Action string `json:"action"`
		} `json:"recall"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		reply(w, http.StatusBadRequest, object{"errors": []object{{"description": "bad body"}}})
		return
	}
	id := r.PathValue("id")
	b.mu.Lock()
	write := fmt.Sprintf("%s=%t", id, body.On.On)
	target := b.find(r.PathValue("type"), id)
	switch {
	case target == nil:
		b.mu.Unlock()
		reply(w, http.StatusNotFound, object{"errors": []object{{"description": "Not Found"}}})
		return
	case body.Recall != nil:
		write = id + "=" + body.Recall.Action
		b.setOn(DeskLight, true)
	default:
		if body.Dimming != nil {
			write += fmt.Sprintf("@%g", body.Dimming.Brightness)
			target["dimming"] = object{"brightness": body.Dimming.Brightness}
			b.emit("update", object{"id": id, "type": target["type"], "dimming": target["dimming"]})
		}
		if body.ColorTemperature != nil {
			write += fmt.Sprintf("~%d", body.ColorTemperature.Mirek)
			b.paint(id, nil, object{"mirek": body.ColorTemperature.Mirek, "mirek_valid": true})
		}
		if body.Color != nil {
			write += fmt.Sprintf("#%g,%g", body.Color.XY.X, body.Color.XY.Y)
			b.paint(id, object{"xy": object{"x": body.Color.XY.X, "y": body.Color.XY.Y}}, nil)
		}
		b.setOn(id, body.On.On)
	}
	b.writes = append(b.writes, write)
	delay := b.delay
	b.mu.Unlock()
	select {
	case <-time.After(delay):
	case <-r.Context().Done():
	}
	reply(w, http.StatusOK, object{"errors": []object{}, "data": []object{ref(id, "light")}})
}

func (b *Bridge) events(w http.ResponseWriter, r *http.Request) {
	stream := make(chan string, 64)
	b.mu.Lock()
	b.streams[stream] = struct{}{}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.streams, stream)
		b.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	send := func(text string) {
		_, _ = w.Write([]byte(text))
		_ = http.NewResponseController(w).Flush()
	}
	send(": hi\n\n")
	for {
		select {
		case <-r.Context().Done():
			return
		case payload, ok := <-stream:
			if !ok {
				return
			}
			send("id: 1:0\ndata: " + strings.TrimSpace(payload) + "\n\n")
		}
	}
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
