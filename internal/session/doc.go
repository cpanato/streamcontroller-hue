// Package session keeps the state of one Hue Bridge in sync.
//
// A Session shares a single event stream among all consumers, merges partial
// updates by resource ID and reads the full state again after each
// reconnection. Commands are serialized per target and never replayed.
//
// Session is safe for concurrent use by multiple goroutines.
package session
