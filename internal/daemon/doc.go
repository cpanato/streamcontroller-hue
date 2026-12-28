// Package daemon exposes a Hue session over a line-delimited JSON protocol.
//
// Each line is one message. The daemon starts by announcing its version:
//
//	{"event":"hello","protocol":5}
//
// Requests carry an id that is echoed in exactly one answer, which has either a
// result or an error:
//
//	{"id":1,"method":"run","params":{"operation":"toggle","type":"light","id":"..."}}
//	{"id":1,"result":{}}
//	{"id":1,"error":{"kind":"unreachable","message":"..."}}
//
// Methods are probe, pair, configure (with a null bridge to disconnect) and
// run, whose operations are those of session.Command. State changes arrive unprompted as {"event":"state","state":{...}}.
package daemon
