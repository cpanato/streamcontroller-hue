package hue

import (
	"encoding/json"
	"fmt"
)

// Resource types used by this module.
const (
	TypeLight        = "light"
	TypeGroupedLight = "grouped_light"
	TypeRoom         = "room"
	TypeZone         = "zone"
	TypeScene        = "scene"
	TypeConnectivity = "zigbee_connectivity"
)

// Ref points at another resource.
type Ref struct {
	ID   string `json:"rid"`
	Type string `json:"rtype"`
}

// ArchetypePlug is the archetype of smart plugs, which are listed as lights.
const ArchetypePlug = "plug"

// Metadata holds what the user chose in the Hue app.
type Metadata struct {
	Name      string `json:"name"`
	Archetype string `json:"archetype,omitempty"`
}

// On is the power state.
type On struct {
	On bool `json:"on"`
}

// Dimming is the brightness as a percentage.
type Dimming struct {
	Brightness float64 `json:"brightness"`
}

// Status is a connectivity status. Scenes use the same field for an object,
// which decodes as an empty Status.
type Status string

// UnmarshalJSON implements json.Unmarshaler.
func (s *Status) UnmarshalJSON(data []byte) error {
	if data[0] != '"' {
		return nil
	}
	return json.Unmarshal(data, (*string)(s))
}

// Resource is the subset of an API v2 resource this module needs. Pointer and
// zero-valued fields are absent, which matters for partial updates.
type Resource struct {
	ID       string    `json:"id"`
	Type     string    `json:"type"`
	Metadata *Metadata `json:"metadata,omitempty"`
	Owner    *Ref      `json:"owner,omitempty"`
	Children []Ref     `json:"children,omitempty"`
	// Services holds the grouped light of a room or zone.
	Services []Ref `json:"services,omitempty"`
	// Group is the room or zone of a scene.
	Group   *Ref     `json:"group,omitempty"`
	On      *On      `json:"on,omitempty"`
	Dimming *Dimming `json:"dimming,omitempty"`
	// Color and ColorTemperature are absent if the lights do not support them.
	Color            *Color            `json:"color,omitempty"`
	ColorTemperature *ColorTemperature `json:"color_temperature,omitempty"`
	// Status is the connectivity of a zigbee_connectivity resource.
	Status Status `json:"status,omitempty"`
}

// Merge returns r with the fields present in update applied.
func (r Resource) Merge(update Resource) Resource {
	if update.Metadata != nil && update.Metadata.Name != "" {
		r.Metadata = update.Metadata
	}
	if update.Owner != nil {
		r.Owner = update.Owner
	}
	if update.Children != nil {
		r.Children = update.Children
	}
	if update.Services != nil {
		r.Services = update.Services
	}
	if update.Group != nil {
		r.Group = update.Group
	}
	if update.Dimming != nil {
		r.Dimming = update.Dimming
	}
	if update.Color != nil && update.Color.XY != nil {
		r.Color = update.Color
	}
	if update.ColorTemperature != nil {
		merged := *update.ColorTemperature
		if merged.Schema == nil && r.ColorTemperature != nil {
			merged.Schema = r.ColorTemperature.Schema
		}
		r.ColorTemperature = &merged
	}
	if update.On != nil {
		r.On = update.On
	}
	if update.Status != "" {
		r.Status = update.Status
	}
	return r
}

// decodeResources keeps only known types. Other types may reuse field names with
// different shapes and must not be decoded.
func decodeResources(raw []json.RawMessage) ([]Resource, error) {
	out := make([]Resource, 0, len(raw))
	for _, item := range raw {
		var head struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(item, &head); err != nil {
			return nil, fmt.Errorf("decoding resource type: %w", err)
		}
		switch head.Type {
		case TypeLight, TypeGroupedLight, TypeRoom, TypeZone, TypeScene, TypeConnectivity:
		default:
			continue
		}
		var r Resource
		if err := json.Unmarshal(item, &r); err != nil {
			return nil, fmt.Errorf("decoding %s: %w", head.Type, err)
		}
		out = append(out, r)
	}
	return out, nil
}
