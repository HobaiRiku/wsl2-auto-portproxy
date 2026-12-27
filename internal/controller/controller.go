package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/reachability"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/registry"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/config"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/proxy"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

type Scanner interface {
	State(ctx context.Context, distro string) (service.Snapshot, error)
	Scan(ctx context.Context, distro string) (service.Snapshot, error)
	ScanPatient(ctx context.Context, distro string) (service.Snapshot, error)
}
type Route struct {
	Distro   string
	Protocol string
	Listen   string
	Target   string
	Remote   int64
	Local    int64
	Host     string
	Max      int
	Idle     time.Duration
	IP       string
	// Mirrored routes lead to the loopback address, which Windows programs
	// share, so the target is checked before every connection.
	Mirrored bool
}

func (r Route) ID() string { return r.Protocol + "/" + r.Listen }

type ProxyStatus struct {
	ID       string `json:"id"`
	Protocol string `json:"protocol"`
	Listen   string `json:"listen"`
	Target   string `json:"target"`
	State    string `json:"state"`
	proxy.Stats
}
type Status struct {
	WSL         service.Snapshot `json:"wsl"`
	Discovered  []Discovered     `json:"discovered"`
	Proxies     []ProxyStatus    `json:"proxies"`
	ConfigError string           `json:"configError,omitempty"`
	// Mirrored lists the WSL ports in mirrored mode, and Mappings the port
	// mappings, the only ports that are proxied there.
	Mirrored *reachability.Report `json:"mirrored,omitempty"`
	Mappings []Mapping            `json:"mappings,omitempty"`
}

// Discovered explains what the planner did with one WSL port, so "why is this
// port not forwarded" can be answered without reading the config rules.
type Discovered struct {
	Protocol string  `json:"protocol"`
	Port     int64   `json:"port"`
	Decision string  `json:"decision"` // forwarded, partial, blocked, ignored, udp-disabled, not-predefined, conflict, not-listening
	Local    []int64 `json:"local,omitempty"`
}
type resource struct {
	route   Route
	proxy   *proxy.Proxy
	err     string
	retry   time.Time
	backoff time.Duration
	// oversize is set once lost datagrams were logged.
	oversize bool
}

// entryFailures spaces out attempts to enter a distribution that did not let
// commands in, because each attempt can hold up everything else using WSL.
type entryFailures struct {
	count      int
	distro, vm string
	err        error
	retry      time.Time
}

const (
	entryRetryFirst = 15 * time.Second
	entryRetryMax   = 10 * time.Minute
)

func (f *entryFailures) same(s service.Snapshot) bool {
	return s.State == "running" && s.Distro == f.distro && s.VM == f.vm
}
func (f *entryFailures) add(s service.Snapshot, err error, now time.Time) {
	if !f.same(s) {
		f.count = 0
	}
	delay := entryRetryMax
	if f.count < 6 {
		delay = min(entryRetryFirst<<f.count, entryRetryMax)
	}
	*f = entryFailures{count: f.count + 1, distro: s.Distro, vm: s.VM, err: err, retry: now.Add(delay)}
}

type Controller struct {
	mu             sync.Mutex
	registry       *registry.Registry
	scanner        Scanner
	logger         *slog.Logger
	resources      map[string]*resource
	observed       service.Snapshot
	last           service.Snapshot
	lastOK         time.Time
	problem        string
	managementPort int
	discovered     []Discovered
	mirrored       *reachability.Report
	mappings       []Mapping
	// IgnoredPorts reads that setting of .wslconfig. It may be nil.
	IgnoredPorts func() []int64
	// holders lists the Windows processes that use a port.
	holders func(protocol string, port int64) ([]uint32, error)
	entry   entryFailures // used only by the scan loop
}

func New(r *registry.Registry, s Scanner, logger *slog.Logger, managementPort int) *Controller {
	return &Controller{registry: r, scanner: s, logger: logger, resources: map[string]*resource{}, observed: service.Snapshot{State: "unknown", NetworkMode: "unknown"}, managementPort: managementPort, holders: service.Holders}
}
func Plan(c config.Config, s service.Snapshot) []Route {
	out := map[string]Route{}
	// Each listen address is its own route, so IPv4 and IPv6 bind, fail and
	// retry separately.
	hosts := c.ListenAddress.Hosts()
	ignored := func(protocol string, port int64) bool {
		ports := c.Ignore.Tcp
		if protocol == "udp" {
			ports = c.Ignore.Udp
		}
		for _, p := range ports {
			if p == port {
				return true
			}
		}
		return false
	}
	route := func(host string, p service.Port, local int64) Route {
		return Route{Distro: s.Distro, Protocol: p.Type, Listen: net.JoinHostPort(host, strconv.FormatInt(local, 10)), Target: net.JoinHostPort(s.IP, strconv.FormatInt(p.Port, 10)), Host: host, Remote: p.Port, Local: local, IP: s.IP, Max: c.MaxConnections, Idle: time.Duration(c.UDPIdleSeconds) * time.Second}
	}
	// Explicit mappings take precedence over auto-discovered same-number ports.
	for _, p := range s.Ports {
		if p.Type == "udp" && !c.UDPEnabled || ignored(p.Type, p.Port) {
			continue
		}
		mappings := c.Predefined.Tcp
		if p.Type == "udp" {
			mappings = c.Predefined.Udp
		}
		for _, m := range mappings {
			if m.Remote == p.Port {
				for _, host := range hosts {
					r := route(host, p, m.Local)
					out[r.ID()] = r
				}
			}
		}
	}
	if !c.OnlyPredefined {
		for _, p := range s.Ports {
			if p.Type == "udp" && !c.UDPEnabled || ignored(p.Type, p.Port) {
				continue
			}
			mapped := false
			mappings := c.Predefined.Tcp
			if p.Type == "udp" {
				mappings = c.Predefined.Udp
			}
			for _, m := range mappings {
				if m.Remote == p.Port {
					mapped = true
				}
			}
			if mapped {
				continue
			}
			for _, host := range hosts {
				r := route(host, p, p.Port)
				if _, exists := out[r.ID()]; !exists {
					out[r.ID()] = r
				}
			}
		}
	}
	routes := make([]Route, 0, len(out))
	for _, r := range out {
		routes = append(routes, r)
	}
	sort.Slice(routes, func(i, j int) bool { return routes[i].ID() < routes[j].ID() })
	return routes
}

// Explain mirrors Plan's rules for every discovered port, plus explicit
// mappings whose WSL port is not listening.
func Explain(c config.Config, s service.Snapshot) []Discovered {
	planned := map[string]Route{}
	for _, r := range Plan(c, s) {
		planned[r.ID()] = r
	}
	contains := func(ports []int64, port int64) bool {
		for _, p := range ports {
			if p == port {
				return true
			}
		}
		return false
	}
	out := []Discovered{}
	listening := map[string]bool{}
	for _, p := range s.Ports {
		listening[p.Type+"/"+strconv.FormatInt(p.Port, 10)] = true
		d := Discovered{Protocol: p.Type, Port: p.Port}
		ignore, mappings := c.Ignore.Tcp, c.Predefined.Tcp
		if p.Type == "udp" {
			ignore, mappings = c.Ignore.Udp, c.Predefined.Udp
		}
		for _, r := range planned {
			if r.Protocol == p.Type && r.Remote == p.Port {
				d.Local = append(d.Local, r.Local)
			}
		}
		slices.Sort(d.Local)
		d.Local = slices.Compact(d.Local) // one entry per listen address
		mapped := false
		for _, m := range mappings {
			mapped = mapped || m.Remote == p.Port
		}
		switch {
		case p.Type == "udp" && !c.UDPEnabled:
			d.Decision = "udp-disabled"
		case contains(ignore, p.Port):
			d.Decision = "ignored"
		case len(d.Local) > 0:
			d.Decision = "forwarded"
		case c.OnlyPredefined && !mapped:
			d.Decision = "not-predefined"
		default:
			// The same-number Windows port is taken by an explicit mapping.
			d.Decision = "conflict"
		}
		out = append(out, d)
	}
	for protocol, mappings := range map[string][]config.PortProxy{"tcp": c.Predefined.Tcp, "udp": c.Predefined.Udp} {
		for _, m := range mappings {
			if !listening[protocol+"/"+strconv.FormatInt(m.Remote, 10)] {
				out = append(out, Discovered{Protocol: protocol, Port: m.Remote, Decision: "not-listening", Local: []int64{m.Local}})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Protocol != out[j].Protocol {
			return out[i].Protocol < out[j].Protocol
		}
		return out[i].Port < out[j].Port
	})
	return out
}
func (c *Controller) Run(ctx context.Context) {
	defer c.Stop()
	// Each scan spawns wsl.exe three times; config edits wake the loop early.
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		c.registry.Reload()
		doc, _, _ := c.registry.Snapshot()
		snapshot, err := c.scan(ctx, doc.Config.Distro, time.Now)
		if ctx.Err() != nil {
			return
		}
		c.Reconcile(ctx, snapshot, err, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-c.registry.Wake():
		}
	}
}

// scan waits longer for WSL only while nothing is forwarded. Otherwise a slow
// scan would keep forwarding to an address that is no longer confirmed. For
// the same reason attempts are spaced out only while nothing is forwarded.
func (c *Controller) scan(ctx context.Context, distro string, now func() time.Time) (service.Snapshot, error) {
	c.mu.Lock()
	idle := len(c.resources) == 0
	c.mu.Unlock()
	if !idle {
		c.entry = entryFailures{}
		return c.scanner.Scan(ctx, distro)
	}
	if now().Before(c.entry.retry) {
		// Lists distributions without entering one, so WSL is not held up.
		state, err := c.scanner.State(ctx, distro)
		if err != nil {
			return state, err
		}
		if c.entry.same(state) {
			return state, c.entry.err
		}
		c.entry = entryFailures{}
	}
	snapshot, err := c.scanner.ScanPatient(ctx, distro)
	var entry *service.EntryError
	if errors.As(err, &entry) {
		c.entry.add(snapshot, err, now())
		return snapshot, err
	}
	// A failed listing says nothing about entering the distribution.
	if err == nil {
		c.entry = entryFailures{}
	}
	return snapshot, err
}
func (c *Controller) Reconcile(ctx context.Context, s service.Snapshot, scanErr error, now time.Time) {
	mirrored := s.State == "running" && s.NetworkMode == "mirrored"
	var ignoredPorts []int64
	if scanErr == nil && mirrored && c.IgnoredPorts != nil {
		ignoredPorts = c.IgnoredPorts()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	doc, ready, problem := c.registry.Snapshot()
	c.problem = problem
	c.discovered = nil
	c.mirrored, c.mappings = nil, nil
	if scanErr != nil {
		if c.observed.Error != scanErr.Error() {
			c.logger.Warn("WSL discovery failed", "error", scanErr)
		}
		if s.Distro != "" || c.lastOK.IsZero() {
			c.observed = s
		}
		c.observed.State = "unknown"
		c.observed.Fail(scanErr)
		if c.lastOK.IsZero() || now.Sub(c.lastOK) > 15*time.Second {
			c.stopLocked()
			return
		}
		if c.last.NetworkMode == "mirrored" {
			// Whether the targets still belong to WSL is not known.
			c.pauseLocked()
			return
		}
		s = c.last
	} else {
		c.observed = s
		c.last = s
		c.lastOK = now
	}
	// Only from a fresh scan: a failed one says nothing about the ports.
	if scanErr == nil && mirrored {
		report := reachability.Check(s)
		c.mirrored = &report
	}
	if ready && s.State == "running" && s.NetworkMode == "nat" {
		c.discovered = Explain(doc.Config, s)
	}
	nat := s.State == "running" && s.NetworkMode == "nat" && net.ParseIP(s.IP) != nil
	if !ready || !nat && !mirrored {
		c.stopLocked()
		return
	}
	var routes []Route
	if nat {
		routes = Plan(doc.Config, s)
	}
	if mirrored {
		routes, c.mappings = planMirrored(doc.Config, s, ignoredPorts, c.managementPort, ownerChoice)
	}
	wanted := map[string]Route{}
	for _, r := range routes {
		wanted[r.ID()] = r
	}
	for id, entry := range c.resources {
		next, exists := wanted[id]
		if !exists || entry.route != next {
			if entry.proxy != nil {
				entry.proxy.Stop()
			}
			delete(c.resources, id)
		}
	}
	for id, route := range wanted {
		entry := c.resources[id]
		if entry == nil {
			entry = &resource{route: route}
			c.resources[id] = entry
		}
		rules := doc.Config.Allowlist.Tcp
		if route.Protocol == "udp" {
			rules = doc.Config.Allowlist.Udp
		}
		nets, restricted := rules[route.Local]
		if entry.proxy != nil {
			entry.proxy.SetPolicy(nets, restricted)
			entry.proxy.SetPaused(false)
			if entry.proxy.Running() {
				c.logOversize(entry)
				continue
			}
			entry.proxy.Stop()
			entry.proxy = nil
		}
		if now.Before(entry.retry) {
			continue
		}
		if route.Protocol == "tcp" && int(route.Local) == c.managementPort {
			entry.err = "port reserved for the management API"
			continue
		}
		p := &proxy.Proxy{Type: route.Protocol, Port: route.Remote, ProxyPort: route.Local, WslIp: route.IP, ListenHost: route.Host, MaxConnections: route.Max, UDPIdleTimeout: route.Idle}
		if route.Mirrored {
			p.Check, p.MaxDatagram = c.targetCheck(route.Protocol, route.Remote), MaxDatagram
		}
		p.SetPolicy(nets, restricted)
		if err := p.StartContext(ctx); err != nil {
			// Retries repeat for as long as IPv6 is missing; log each cause once.
			if entry.err != err.Error() {
				c.logger.Warn("proxy blocked", "listen", route.Listen, "protocol", route.Protocol, "error", err)
			}
			entry.err = err.Error()
			if entry.backoff == 0 {
				entry.backoff = time.Second
			} else {
				entry.backoff *= 2
			}
			if entry.backoff > 30*time.Second {
				entry.backoff = 30 * time.Second
			}
			entry.retry = now.Add(entry.backoff)
			continue
		}
		entry.proxy = p
		entry.err = ""
		entry.backoff = 0
		c.logger.Info("proxy listening", "protocol", route.Protocol, "listen", route.Listen, "target", route.Target)
	}
}
func (c *Controller) logOversize(entry *resource) {
	if entry.oversize || entry.proxy.Stats().Oversize == 0 {
		return
	}
	entry.oversize = true
	c.logger.Warn("dropped UDP datagrams that are too large for mirrored mode", "listen", entry.route.Listen, "maxBytes", MaxDatagram)
}
func (c *Controller) stopLocked() {
	for id, entry := range c.resources {
		if entry.proxy != nil {
			entry.proxy.Stop()
		}
		delete(c.resources, id)
	}
}
func (c *Controller) Stop() { c.mu.Lock(); defer c.mu.Unlock(); c.stopLocked() }
func (c *Controller) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := Status{WSL: c.observed, Discovered: append([]Discovered{}, c.discovered...), Proxies: make([]ProxyStatus, 0, len(c.resources)), ConfigError: c.problem, Mirrored: c.mirrored, Mappings: slices.Clone(c.mappings)}
	for id, entry := range c.resources {
		state := "blocked"
		stats := proxy.Stats{Error: entry.err}
		if entry.proxy != nil {
			stats = entry.proxy.Stats()
			if entry.proxy.Running() {
				state = "active"
			} else {
				state = "error"
			}
			if c.observed.State == "unknown" {
				state = "stale"
			}
		}
		out.Proxies = append(out.Proxies, ProxyStatus{ID: id, Protocol: entry.route.Protocol, Listen: entry.route.Listen, Target: entry.route.Target, State: state, Stats: stats})
	}
	sort.Slice(out.Proxies, func(i, j int) bool { return out.Proxies[i].ID < out.Proxies[j].ID })
	// A planned route only counts as forwarded once some Windows port is bound,
	// and as partial while that port is missing on another listen address.
	active, inactive := map[string]bool{}, map[string]bool{}
	for _, p := range out.Proxies {
		_, port, _ := net.SplitHostPort(p.Listen)
		target := inactive
		if p.State == "active" || p.State == "stale" {
			target = active
		}
		target[p.Protocol+"/"+port] = true
	}
	bound := func(protocol, decision string, locals ...int64) string {
		if decision != "forwarded" {
			return decision
		}
		open, partial := false, false
		for _, local := range locals {
			key := protocol + "/" + strconv.FormatInt(local, 10)
			open = open || active[key]
			partial = partial || active[key] && inactive[key]
		}
		if !open {
			return "blocked"
		}
		if partial {
			return "partial"
		}
		return decision
	}
	for i, d := range out.Discovered {
		out.Discovered[i].Decision = bound(d.Protocol, d.Decision, d.Local...)
	}
	for i, m := range out.Mappings {
		out.Mappings[i].State = bound(m.Protocol, m.State, m.Port)
	}
	return out
}
func (c *Controller) String() string {
	s := c.Status()
	return fmt.Sprintf("WSL %s (%s), %d proxies", s.WSL.Distro, s.WSL.State, len(s.Proxies))
}
