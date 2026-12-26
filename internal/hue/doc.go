// Package hue is a client for the local Philips Hue API v2.
//
// The Bridge is identified by the SHA-256 of its TLS certificate, recorded when
// it is first seen. The pin is checked during the TLS handshake, so the
// application key is never sent to a host whose certificate changed.
//
// Client is safe for concurrent use by multiple goroutines.
package hue
