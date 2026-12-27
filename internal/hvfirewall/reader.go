package hvfirewall

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	cacheTime = 60 * time.Second
	// minAge limits how often a caller of the local API can start PowerShell.
	minAge      = 3 * time.Second
	readTimeout = 25 * time.Second
	// waitTime stays below the API's write timeout.
	waitTime = 6 * time.Second
)

// View is the last known state of the firewall. State is ok, reading (no
// result yet), unsupported or unreadable; only ok comes with a Policy.
type View struct {
	State     string
	Error     string
	CheckedAt time.Time
	Policy    *Policy
}

// Reader reads the firewall on demand and caches the result, because starting
// PowerShell is slow. It cannot change anything. The zero value is ready.
type Reader struct {
	Run Runner

	mu      sync.Mutex
	last    *View
	running chan struct{}
	now     func() time.Time
	wait    time.Duration
}

func (r *Reader) clock() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// View returns the cached state, reading it again when it is too old or
// refresh is set. A read that takes long continues in the background.
func (r *Reader) View(ctx context.Context, refresh bool) View {
	limit := cacheTime
	if refresh {
		limit = minAge
	}
	r.mu.Lock()
	if r.last != nil && r.clock().Sub(r.last.CheckedAt) < limit {
		defer r.mu.Unlock()
		return *r.last
	}
	if r.running == nil {
		r.running = make(chan struct{})
		go r.read(r.running)
	}
	done, wait := r.running, r.wait
	r.mu.Unlock()
	if wait == 0 {
		wait = waitTime
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	case <-ctx.Done():
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.last == nil {
		return View{State: "reading"}
	}
	return *r.last
}

func (r *Reader) read(done chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	policy, err := Manager{Run: r.Run}.Read(ctx)
	view := NewView(policy, err, r.clock())
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last = &view
	r.running = nil
	close(done)
}

// errNoRules covers a read that succeeds but is not complete: Windows has
// built-in rules, so an empty list may only mean that this account cannot see
// them. Taking it at its word would show open ports as blocked.
var errNoRules = errors.New("Windows returned no active Hyper-V firewall rules, which can mean that this account may not read them")

// NewView turns the result of one read into a state.
func NewView(p Policy, err error, at time.Time) View {
	if errors.Is(err, ErrUnsupported) {
		return View{State: "unsupported", CheckedAt: at}
	}
	if err == nil && len(p.Rules) == 0 {
		err = errNoRules
	}
	if err != nil {
		return View{State: "unreadable", Error: err.Error(), CheckedAt: at}
	}
	return View{State: "ok", CheckedAt: at, Policy: &p}
}
