// Package live sends changes to open pages.
package live

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Event is one change.
type Event struct {
	ID     string
	Person string // who may see it, empty for everyone
	Type   string
	Data   any
}

const kept = 512

// Hub keeps recent events, so a page that lost its connection can catch up.
type Hub struct {
	mu     sync.Mutex
	boot   string
	next   int64
	recent []Event
	subs   map[chan Event]string
}

// New returns an empty hub.
func New() *Hub {
	return &Hub{boot: strconv.FormatInt(time.Now().UnixNano(), 36), subs: map[chan Event]string{}}
}

// All subscribes to the events of everyone. Only parts of Cairn itself use it.
const All = "*"

// Publish sends an event to every open page of one person, or of everyone
// when person is empty.
func (h *Hub) Publish(person, kind string, data any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	e := Event{ID: fmt.Sprintf("%s-%d", h.boot, h.next), Person: person, Type: kind, Data: data}
	h.recent = append(h.recent, e)
	if len(h.recent) > kept {
		h.recent = append([]Event(nil), h.recent[len(h.recent)-kept/2:]...)
	}
	for c, who := range h.subs {
		if person != "" && who != person && who != All {
			continue
		}
		select {
		case c <- e:
		default: // too slow: close it, and the page reconnects and catches up
			delete(h.subs, c)
			close(c)
		}
	}
}

// Subscribe returns missed events and a channel of new ones. If the missed
// events are no longer known, reset is true and the page must load again.
func (h *Hub) Subscribe(person, last string) (missed []Event, reset bool, c chan Event, stop func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if last != "" {
		boot, n, _ := strings.Cut(last, "-")
		seen, err := strconv.ParseInt(n, 10, 64)
		oldest := h.next - int64(len(h.recent))
		if err != nil || boot != h.boot || seen < oldest || seen > h.next {
			reset = true
		} else {
			for _, e := range h.recent[seen-oldest:] {
				if e.Person == "" || e.Person == person || person == All {
					missed = append(missed, e)
				}
			}
		}
	}
	c = make(chan Event, 256)
	h.subs[c] = person
	return missed, reset, c, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.subs[c]; ok {
			delete(h.subs, c)
			close(c)
		}
	}
}
