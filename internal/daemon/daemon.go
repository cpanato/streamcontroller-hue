package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sync"

	"github.com/cpanato/streamcontroller-hue/internal/hue"
	"github.com/cpanato/streamcontroller-hue/internal/session"
)

const (
	protocolVersion = 5
	maxLine         = 1 << 20
)

type request struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type response struct {
	ID     int64    `json:"id"`
	Result any      `json:"result,omitempty"`
	Error  *failure `json:"error,omitempty"`
}

type failure struct {
	Kind    hue.Kind `json:"kind"`
	Message string   `json:"message"`
}

type server struct {
	writeMu sync.Mutex
	out     *json.Encoder

	mu      sync.Mutex
	current *active
}

// active is the running session and the means to stop it.
type active struct {
	session *session.Session
	cancel  context.CancelFunc
	done    chan struct{}
}

// Serve handles requests from in until it ends or ctx is done. Reaching the end
// of in is the normal way to stop, so that the daemon never outlives its parent.
func Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := &server{out: json.NewEncoder(out)}
	s.write(map[string]any{"event": "hello", "protocol": protocolVersion})

	lines := make(chan []byte)
	readErr := make(chan error, 1)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(in)
		scanner.Buffer(nil, maxLine)
		for scanner.Scan() {
			select {
			case lines <- append([]byte(nil), scanner.Bytes()...):
			case <-ctx.Done():
				return
			}
		}
		readErr <- scanner.Err()
	}()

	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
		s.replace(nil)
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case line, ok := <-lines:
			if !ok {
				select {
				case err := <-readErr:
					return err
				default:
					return nil
				}
			}
			var req request
			if err := json.Unmarshal(line, &req); err != nil {
				// The line is not logged because it may hold the key.
				slog.ErrorContext(ctx, "ignoring malformed request")
				continue
			}
			if req.Method == "configure" {
				// Handled in order, so later requests see the new session.
				s.answer(req.ID, func() (any, error) { return s.configure(ctx, req.Params) })
				continue
			}
			perform := func() (any, error) { return handle(ctx, req) }
			if req.Method == "run" {
				// Queued here, so commands take effect in the order they arrive.
				perform = s.command(ctx, req.Params)
			}
			wg.Go(func() { s.answer(req.ID, perform) })
		}
	}
}

func (s *server) write(message any) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.out.Encode(message); err != nil {
		slog.Error("writing message", "error", err)
	}
}

func (s *server) answer(id int64, run func() (any, error)) {
	result, err := run()
	if err != nil {
		s.write(response{ID: id, Error: &failure{Kind: hue.KindOf(err), Message: err.Error()}})
		return
	}
	s.write(response{ID: id, Result: result})
}

func handle(ctx context.Context, req request) (any, error) {
	switch req.Method {
	case "probe":
		var p struct {
			Address string `json:"address"`
		}
		if err := decode(req.Params, &p); err != nil {
			return nil, err
		}
		return hue.Probe(ctx, p.Address)
	case "pair":
		var p struct {
			Address string `json:"address"`
			Pin     string `json:"pin"`
		}
		if err := decode(req.Params, &p); err != nil {
			return nil, err
		}
		return hue.Pair(ctx, p.Address, p.Pin)
	default:
		return nil, hue.Errorf(hue.KindInvalid, "unknown method %q", req.Method)
	}
}

func (s *server) command(ctx context.Context, params json.RawMessage) func() (any, error) {
	var cmd session.Command
	if err := decode(params, &cmd); err != nil {
		return func() (any, error) { return nil, err }
	}
	s.mu.Lock()
	current := s.current
	s.mu.Unlock()
	if current == nil {
		return func() (any, error) { return nil, hue.Errorf(hue.KindAuth, "no bridge configured") }
	}
	perform := current.session.Start(ctx, cmd)
	return func() (any, error) { return struct{}{}, perform() }
}

func (s *server) configure(ctx context.Context, params json.RawMessage) (any, error) {
	var p struct {
		Bridge *hue.Credentials `json:"bridge"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if p.Bridge == nil {
		s.replace(nil)
		s.publish(session.State{Reason: hue.KindAuth, Targets: []session.Target{}})
		return struct{}{}, nil
	}
	client, err := hue.New(*p.Bridge)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(ctx)
	next := &active{session: session.New(client, s.publish), cancel: cancel, done: make(chan struct{})}
	s.replace(next)
	go func() {
		defer close(next.done)
		next.session.Run(ctx)
	}()
	return struct{}{}, nil
}

func (s *server) publish(state session.State) {
	s.write(map[string]any{"event": "state", "state": state})
}

// replace waits for the previous session to stop, so that it cannot publish
// after the next one starts.
func (s *server) replace(next *active) {
	s.mu.Lock()
	previous := s.current
	s.current = next
	s.mu.Unlock()
	if previous != nil {
		previous.cancel()
		<-previous.done
	}
}

func decode(params json.RawMessage, target any) error {
	if err := json.Unmarshal(params, target); err != nil {
		return &hue.Error{Kind: hue.KindInvalid, Err: fmt.Errorf("decoding params: %w", err)}
	}
	return nil
}
