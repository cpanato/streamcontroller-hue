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
	TypeConnectivity = "zigbee_connectivity"
)

// Ref points at another resource.
type Ref struct {
	ID   string `json:"rid"`
	Type string `json:"rtype"`
}

// Metadata holds the user visible name.
type Metadata struct {
	Name string `json:"name"`
}

// On is the power state.
type On struct {
	On bool `json:"on"`
}

// Resource is the subset of an API v2 resource this module needs. Pointer and
// zero-valued fields are absent, which matters for partial updates.
type Resource struct {
	ID       string    `json:"id"`
	Type     string    `json:"type"`
	Metadata *Metadata `json:"metadata,omitempty"`
	Owner    *Ref      `json:"owner,omitempty"`
	Children []Ref     `json:"children,omitempty"`
	On       *On       `json:"on,omitempty"`
	// Status is the connectivity of a zigbee_connectivity resource.
	Status string `json:"status,omitempty"`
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
	if update.On != nil {
		r.On = update.On
	}
	if update.Status != "" {
		r.Status = update.Status
	}
	return r
}

// decodeResources keeps only known types. Other types reuse field names with
// different shapes (a scene has an object as status) and must not be decoded.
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
		case TypeLight, TypeGroupedLight, TypeRoom, TypeConnectivity:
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
