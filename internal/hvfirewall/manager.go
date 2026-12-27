package hvfirewall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Runner runs one of the fixed scripts, with input on standard input.
type Runner func(ctx context.Context, script string, input []byte) ([]byte, error)

// Manager changes wslpp's own rules. It needs administrator rights and must
// only be used by a command the user ran, never by the local API.
type Manager struct{ Run Runner }

func (m Manager) call(ctx context.Context, script string, input any) (Policy, error) {
	var data []byte
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return Policy{}, err
		}
		data = encoded
	}
	run := m.Run
	if run == nil {
		run = runPowerShell
	}
	out, err := run(ctx, script, data)
	if err != nil {
		return Policy{}, err
	}
	return decode(out)
}

// Read returns the current rules and settings without changing anything.
func (m Manager) Read(ctx context.Context) (Policy, error) { return m.call(ctx, readScript, nil) }

type change struct {
	Name     string   `json:"name"`
	Protocol string   `json:"protocol"`
	Port     int      `json:"port"`
	Sources  []string `json:"sources"`
}

// Allow adds wslpp's rule for one port, or changes who it lets in. An existing
// rule is changed in place, so a failure cannot leave the port without one.
func (m Manager) Allow(ctx context.Context, p Policy, protocol string, port int, sources []string) error {
	remote := slices.Clone(sources)
	if len(remote) == 0 {
		remote = []string{anyValue}
	}
	c := change{Name: RuleName(protocol, port), Protocol: strings.ToUpper(protocol), Port: port, Sources: remote}
	existing, err := p.own(c.Name)
	if err != nil {
		return err
	}
	if existing == nil {
		_, err = m.call(ctx, createScript, c)
		return err
	}
	if !existing.intact(protocol, port) {
		return fmt.Errorf("the rule %s was changed outside wslpp; run %q first, then allow the port again", c.Name, RevokeCommand(protocol, port))
	}
	_, err = m.call(ctx, updateScript, c)
	return err
}

// Remove deletes the named rules if wslpp added them. Without names it does
// nothing.
func (m Manager) Remove(ctx context.Context, p Policy, names []string) error {
	if len(names) == 0 {
		return nil
	}
	for _, name := range names {
		rule, err := p.own(name)
		if err != nil {
			return err
		}
		if rule == nil {
			return fmt.Errorf("there is no rule %s added by wslpp", name)
		}
	}
	_, err := m.call(ctx, removeScript, struct {
		Names []string `json:"names"`
	}{names})
	return err
}

// Clean deletes every rule wslpp added. A system without the Hyper-V firewall
// has none. The rules are deleted one by one, so when that fails they are read
// again to tell which remain; if that fails too, remaining holds all of them.
// After an error without remaining names, the rules could not be read at all.
func (m Manager) Clean(ctx context.Context) (removed, remaining []string, err error) {
	p, err := m.Read(ctx)
	if errors.Is(err, ErrUnsupported) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	names := p.ownNames()
	err = m.Remove(ctx, p, names)
	if err == nil {
		return names, nil, nil
	}
	// The removal may have used up the caller's time.
	again, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	after, readErr := m.Read(again)
	if readErr != nil {
		return nil, names, err
	}
	remaining = after.ownNames()
	removed = slices.DeleteFunc(names, func(name string) bool { return slices.Contains(remaining, name) })
	if len(remaining) == 0 {
		return removed, nil, nil
	}
	return removed, remaining, err
}

func (p Policy) ownNames() []string {
	names := []string{}
	for _, r := range p.Own() {
		names = append(names, r.Name)
	}
	return names
}

// own finds the rule with wslpp's name for a port, and refuses one that
// someone else gave that name.
func (p Policy) own(name string) (*Rule, error) {
	for _, r := range p.Saved {
		if !strings.EqualFold(r.Name, name) {
			continue
		}
		if !r.Owned() {
			return nil, fmt.Errorf("a rule named %s exists, but wslpp did not add it; nothing was changed", r.Name)
		}
		return &r, nil
	}
	return nil, nil
}

// Find returns wslpp's rule for a port, or nil.
func (p Policy) Find(protocol string, port int) (*Rule, error) {
	return p.own(RuleName(protocol, port))
}

// intact reports whether only the sources may differ from what Allow creates.
// Nothing else can be changed back in place.
func (r Rule) intact(protocol string, port int) bool {
	profiles, known := parseProfiles(r.Profiles)
	return r.enabled() && r.allows() && strings.EqualFold(r.Protocol, protocol) &&
		slices.Equal(r.LocalPorts, []string{strconv.Itoa(port)}) &&
		isAny(r.RemotePorts) && isAny(r.LocalAddresses) && known && len(profiles) == len(profileNames)
}
