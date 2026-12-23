package webapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sk3y04/provenance-engine/engine"
)

// SSE house pattern (ported from the private local-v1 contract):
//
//   - every event carries a monotonic per-job `sequence` used as the SSE id;
//   - clients resume with Last-Event-ID and the hub replays everything after
//     it from a bounded per-job buffer;
//   - the stream ends after the terminal-state event is delivered;
//   - heartbeat comments keep intermediaries from timing out idle streams.
//
// The hub is transport-only: it never decides job semantics. Runners publish
// through Publish; the job registry (M2) owns state. Publishing never blocks
// the engine: every subscriber channel is bounded and every send is
// non-blocking. A subscriber that falls behind is closed with its Overflow
// flag set, so its handler can distinguish "stream ended" from "reconnect and
// replay from your last id".
//
// Concurrency: every channel operation (send, close, replay) happens under
// the job stream's mutex. Fan-out is non-blocking, so holding it is cheap and
// eliminates send-after-close panics between concurrent publishers.

const (
	// eventBuffer caps replay history per job and each subscriber channel.
	eventBuffer = 256
	// heartbeatInterval is the idle-stream comment cadence.
	heartbeatInterval = 20 * time.Second
)

// StreamEvent is one buffered SSE frame.
type StreamEvent struct {
	id       int64
	name     string
	payload  []byte
	terminal bool
}

type streamEvent = StreamEvent

// Subscriber is a registered SSE stream subscription.
type Subscriber struct {
	ch chan StreamEvent
	// Overflow is set (by Publish, under the stream mutex) when a send could
	// not be queued: the channel is closed and the handler must resync.
	Overflow bool
}

type subscriber = Subscriber

type jobStream struct {
	mu     sync.Mutex
	nextID int64
	buffer []streamEvent
	subs   map[*subscriber]struct{}
	closed bool
}

// Hub fans job events out to SSE subscribers. Safe for concurrent use.
type Hub struct {
	mu     sync.Mutex
	jobs   map[string]*jobStream
	global map[*globalSub]struct{}
}

type globalSub struct {
	ch chan GlobalEvent
}

// GlobalEvent is an event fanned out on the global /v1/events stream.
type GlobalEvent struct {
	JobID string
	Frame StreamEvent
}

// NewHub constructs an empty hub.
func NewHub() *Hub {
	return &Hub{jobs: map[string]*jobStream{}, global: map[*globalSub]struct{}{}}
}

func (h *Hub) stream(jobID string) *jobStream {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.jobs[jobID]
	if !ok {
		s = &jobStream{subs: map[*subscriber]struct{}{}}
		h.jobs[jobID] = s
	}
	return s
}

// sequenceSetter lets a payload stamp its own monotonic sequence after the
// hub assigns the frame ID, so the wire `sequence` always equals the SSE id.
type sequenceSetter interface {
	setSequence(int64)
}

// Publish assigns the next sequence, appends the event to the replay buffer
// and fans it out. terminal closes the stream after this event: subscribers
// drain the buffered frames and their channels are then closed.
func (h *Hub) Publish(jobID, name string, payload any, terminal bool) error {
	s := h.stream(jobID)

	h.mu.Lock()
	globals := make([]*globalSub, 0, len(h.global))
	for g := range h.global {
		globals = append(globals, g)
	}
	h.mu.Unlock()

	s.mu.Lock()
	s.nextID++
	if seq, ok := payload.(sequenceSetter); ok {
		seq.setSequence(s.nextID)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		s.mu.Unlock()
		return fmt.Errorf("marshal event: %w", err)
	}
	frame := streamEvent{id: s.nextID, name: name, payload: data, terminal: terminal}
	s.buffer = append(s.buffer, frame)
	if len(s.buffer) > eventBuffer {
		s.buffer = s.buffer[len(s.buffer)-eventBuffer:]
	}
	for sub := range s.subs {
		select {
		case sub.ch <- frame:
		default:
			sub.Overflow = true
			close(sub.ch)
		}
	}
	if terminal {
		for sub := range s.subs {
			// Close only channels that still have the frame queued or are
			// empty; already-overflowed channels were closed above. A closed
			// channel must never be closed twice or sent to.
			if !sub.Overflow {
				close(sub.ch)
			}
		}
		s.closed = true
	}
	s.mu.Unlock()

	for _, g := range globals {
		select {
		case g.ch <- GlobalEvent{JobID: jobID, Frame: frame}:
		default:
			// The global hub drops for slow subscribers: the per-job stream
			// is the reliable path; /v1/events is a dashboard convenience.
		}
	}
	return nil
}

// PublishEngine maps an engine event onto the wire shape and publishes it.
func (h *Hub) PublishEngine(jobID string, e engine.Event, terminal bool) error {
	payload := jobEventPayload{
		Kind:    string(e.Kind),
		Stage:   string(e.Stage),
		URL:     e.URL,
		ItemRef: e.ItemRef,
		Written: e.Written,
		Total:   e.Total,
		Attempt: e.Attempt,
		Reason:  e.Reason,
		Detail:  e.Detail,
	}
	if e.Summary != nil {
		payload.Summary = summaryDTOFromCounts(e.Summary)
	}
	if e.Err != nil {
		payload.Error = &eventError{Code: string(engine.ErrorKindOf(e.Err)), Message: e.Err.Error()}
	}
	if terminal {
		payload.State = "completed"
	}
	// Pass a pointer so Publish can stamp the monotonic sequence into the
	// payload before marshaling (sequenceSetter has a pointer receiver).
	return h.Publish(jobID, string(e.Kind), &payload, terminal)
}

// summaryDTO is the contract's JobEvent.summary object. engine.Counts uses
// different field names (Discovered/Succeeded), so counts are remapped here
// before they reach the wire — the contract spelling is total/done/failed/
// skipped, and engine.Counts would otherwise marshal capitalized keys.
type summaryDTO struct {
	Total   int64 `json:"total"`
	Done    int64 `json:"done"`
	Failed  int64 `json:"failed"`
	Skipped int64 `json:"skipped"`
}

func summaryDTOFromCounts(c *engine.Counts) *summaryDTO {
	if c == nil {
		return nil
	}
	return &summaryDTO{Total: c.Discovered, Done: c.Succeeded, Failed: c.Failed, Skipped: c.Skipped}
}

// setSequence stamps the frame's monotonic sequence; Publish calls it after
// assigning the frame ID so the wire `sequence` always equals the SSE id.
func (p *jobEventPayload) setSequence(id int64) { p.Sequence = id }

type eventError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// jobEventPayload is the wire shape of one SSE data frame (contract: JobEvent).
type jobEventPayload struct {
	Kind     string      `json:"kind"`
	Sequence int64       `json:"sequence"`
	Stage    string      `json:"stage,omitempty"`
	URL      string      `json:"url,omitempty"`
	ItemRef  string      `json:"itemRef,omitempty"`
	Written  int64       `json:"written,omitempty"`
	Total    int64       `json:"total,omitempty"`
	Attempt  int         `json:"attempt,omitempty"`
	Reason   string      `json:"reason,omitempty"`
	Detail   string      `json:"detail,omitempty"`
	Error    *eventError `json:"error,omitempty"`
	Summary  *summaryDTO `json:"summary,omitempty"`
	State    string      `json:"state,omitempty"`
}

// Subscribe attaches a subscriber and replays everything after lastEventID
// from the buffer before going live. The returned cancel function removes
// the subscription. A closed channel means the stream ended (terminal
// delivered) or the subscriber overflowed; Overflow tells them apart.
func (h *Hub) Subscribe(jobID string, lastEventID string) (frames <-chan StreamEvent, sub *Subscriber, cancel func(), err error) {
	s := h.stream(jobID)
	after := int64(0)
	if lastEventID != "" {
		n, parseErr := strconv.ParseInt(lastEventID, 10, 64)
		if parseErr != nil {
			return nil, nil, nil, &APIError{Code: CodeValidation, Message: "Last-Event-ID must be an integer", Status: http.StatusBadRequest}
		}
		after = n
	}
	newSub := &Subscriber{ch: make(chan StreamEvent, eventBuffer)}

	s.mu.Lock()
	for _, f := range s.buffer {
		if f.id > after {
			newSub.ch <- f
		}
	}
	s.subs[newSub] = struct{}{}
	if s.closed {
		// The job is terminal: nothing more will ever be published, so close
		// after the replay instead of waiting for a publisher that will not come.
		delete(s.subs, newSub)
		close(newSub.ch)
	}
	s.mu.Unlock()

	return newSub.ch, newSub, func() {
		s.mu.Lock()
		delete(s.subs, newSub)
		s.mu.Unlock()
	}, nil
}

// GlobalSubscribe attaches a subscriber to the /v1/events hub stream.
func (h *Hub) GlobalSubscribe() (<-chan GlobalEvent, func()) {
	g := &globalSub{ch: make(chan GlobalEvent, eventBuffer)}
	h.mu.Lock()
	h.global[g] = struct{}{}
	h.mu.Unlock()
	return g.ch, func() {
		h.mu.Lock()
		delete(h.global, g)
		h.mu.Unlock()
	}
}

// serveSSE writes frames to the response until the channel closes, the
// terminal frame arrives, or the client disconnects. Heartbeat comments keep
// intermediaries from timing out idle streams.
func serveSSE(w http.ResponseWriter, r *http.Request, frames <-chan streamEvent) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// Disable reverse-proxy buffering for SSE (documented in the deploy README).
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	heartbeat := time.NewTicker(heartbeatInterval)
	defer heartbeat.Stop()
	for {
		select {
		case f, ok := <-frames:
			if !ok {
				return
			}
			var buf strings.Builder
			fmt.Fprintf(&buf, "id: %d\n", f.id)
			if f.name != "" {
				fmt.Fprintf(&buf, "event: %s\n", f.name)
			}
			fmt.Fprintf(&buf, "data: %s\n\n", f.payload)
			if _, err := io.WriteString(w, buf.String()); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
			if f.terminal {
				return
			}
		case <-heartbeat.C:
			if _, err := io.WriteString(w, ": heartbeat\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}
