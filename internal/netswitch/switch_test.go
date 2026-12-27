package netswitch

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/netmode"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/wslconfig"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

const (
	before = "\ufeff# mine \xb2\xe2\r\n[wsl2]\nmemory=4GB\r\n networkingMode = nat # why\r\nswap=0"
	after  = "\ufeff# mine \xb2\xe2\r\n[wsl2]\nmemory=4GB\r\n networkingMode = mirrored # why\r\nswap=0"
)

// pc is a Windows PC with WSL, which reads .wslconfig when it starts.
type pc struct {
	t         *testing.T
	home      string
	mu        sync.Mutex
	mode      string
	running   []string
	shutdowns int
	starts    []string
	out       bytes.Buffer

	input       []string // answers, one per question
	onQuestion  func(int)
	interactive bool
	files       fileOperations
	timing      timing
	elevated    bool
	owner       error
	windows     string
	hook        func(command string, n int) (stdout string, err error, handled bool)
	calls       map[string]int
	cancel      context.CancelFunc
	fallback    bool // WSL cannot use mirrored mode
}

func newPC(t *testing.T, text string) *pc {
	p := &pc{t: t, home: t.TempDir(), mode: "nat", running: []string{"Ubuntu", "docker-desktop"}, interactive: true, files: systemFiles(), windows: "10.0.26100", calls: map[string]int{},
		timing: timing{shutdown: time.Second, start: 5 * time.Second, notice: time.Hour, retry: time.Millisecond}}
	if text != "" {
		p.save(text)
	}
	return p
}
func (p *pc) config() string { return filepath.Join(p.home, ".wslconfig") }
func (p *pc) save(text string) {
	p.t.Helper()
	if err := os.WriteFile(p.config(), []byte(text), 0600); err != nil {
		p.t.Fatal(err)
	}
}
func (p *pc) text() string {
	data, err := os.ReadFile(p.config())
	if errors.Is(err, fs.ErrNotExist) {
		return "(none)"
	}
	return string(data)
}
func (p *pc) phase() string {
	r, err := wslconfig.LoadRecord(p.home)
	if err != nil {
		p.t.Fatal(err)
	}
	if r == nil {
		return ""
	}
	return r.Phase
}
func (p *pc) backups() []string {
	found, _ := filepath.Glob(filepath.Join(p.home, ".wslconfig.wslpp-*.bak"))
	return found
}

// tree is everything in the profile, to prove that nothing was written.
func (p *pc) tree() string {
	var out strings.Builder
	filepath.WalkDir(p.home, func(path string, d fs.DirEntry, _ error) error {
		out.WriteString(path + "\n")
		if !d.IsDir() {
			data, _ := os.ReadFile(path)
			out.Write(data)
		}
		return nil
	})
	return out.String()
}

func (p *pc) boot(distro string) {
	if len(p.running) == 0 {
		data, _ := os.ReadFile(p.config())
		p.mode, _, _ = wslconfig.Mode(data)
		if p.mode == "" || p.fallback && p.mode == "mirrored" {
			p.mode = "nat"
		}
	}
	if !slices.Contains(p.running, distro) {
		p.running = append(p.running, distro)
		p.starts = append(p.starts, distro)
	}
}

func (p *pc) wsl(ctx context.Context, args ...string) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	name := map[string]string{"--list --verbose": "list", "--list --running --quiet": "running", "--shutdown": "shutdown"}[strings.Join(args, " ")]
	if name == "" {
		name = "scan"
		if args[len(args)-1] == modeScript {
			name = "start"
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls[name]++
	if p.hook != nil {
		hook, n := p.hook, p.calls[name]
		p.mu.Unlock()
		stdout, err, handled := hook(name, n)
		p.mu.Lock()
		if handled {
			return stdout, "", err
		}
	}
	switch name {
	case "list":
		return "  NAME STATE VERSION\n* Ubuntu Running 2\n  docker-desktop Running 2\n  Debian Stopped 2\n", "", nil
	case "running":
		return strings.Join(p.running, "\n"), "", nil
	case "shutdown":
		p.shutdowns++
		p.running = nil
		return "", "", nil
	case "scan":
		return "@@mode " + p.mode + "\n@@uptime 60 1\n@@ip\n[{\"addr_info\":[{\"family\":\"inet\",\"scope\":\"global\",\"local\":\"172.20.0.2\"}]}]\n@@ports\n", "", nil
	}
	p.boot(args[1])
	warning := ""
	if p.fallback {
		warning = "wsl: Mirrored networking mode is not supported\x1b[2J"
	}
	return "@@mode " + p.mode + "\n", warning, nil
}

// answers gives one line per read, so each question can have a side effect.
type answers struct {
	p *pc
	n int
}

func (a *answers) Read(b []byte) (int, error) {
	a.n++
	if a.p.onQuestion != nil {
		a.p.onQuestion(a.n)
	}
	if a.n > len(a.p.input) {
		return 0, errors.New("EOF")
	}
	return copy(b, a.p.input[a.n-1]+"\n"), nil
}

func (p *pc) switcher() *Switcher {
	return &Switcher{
		In: &answers{p: p}, Out: &p.out, Interactive: p.interactive,
		Elevated: func() (bool, error) { return p.elevated, nil }, Owner: func() error { return p.owner }, Profile: func() (string, error) { return p.home, nil },
		WSL: p.wsl,
		Check: func(service.Snapshot) netmode.Report {
			return netmode.Report{Windows: netmode.Value{Value: p.windows}, WSL: netmode.Value{Value: "2.4.11.0"}}
		},
		Impact: func(mode string, _ service.Snapshot) []string { return []string{"IMPACT " + mode} },
		files:  p.files, timing: p.timing,
	}
}
func (p *pc) context() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.t.Cleanup(cancel)
	return ctx
}
func (p *pc) set(mode string, o Options, input ...string) error {
	p.input = input
	p.out.Reset()
	return p.switcher().Set(p.context(), mode, o)
}
func (p *pc) restore(o Options, input ...string) error {
	p.input = input
	p.out.Reset()
	return p.switcher().Restore(p.context(), o)
}
func (p *pc) wants(name string, texts ...string) {
	p.t.Helper()
	for _, text := range texts {
		if !strings.Contains(p.out.String(), text) {
			p.t.Errorf("%s: missing %q in\n%s", name, text, p.out.String())
		}
	}
}

func TestSwitchAndRestore(t *testing.T) {
	p := newPC(t, before)
	if err := p.set("mirrored", Options{}, "mirrored"); err != nil {
		t.Fatalf("%v\n%s", err, p.out.String())
	}
	if p.text() != after || p.mode != "mirrored" || p.shutdowns != 1 || !slices.Equal(p.starts, []string{"Ubuntu"}) || p.phase() != wslconfig.PhaseDone {
		t.Errorf("%q %s, %d shutdowns, started %v, %s", p.text(), p.mode, p.shutdowns, p.starts, p.phase())
	}
	if saved, _ := os.ReadFile(p.backups()[0]); string(saved) != before {
		t.Errorf("backup %q", saved)
	}
	p.wants("set", `line 4 changes: networkingMode goes from "nat" to "mirrored"`, "UNSAVED WORK IS LOST", "- docker-desktop (Docker Desktop", "IMPACT mirrored", "put back and WSL is restarted once more", "Backup: ", "now uses mirrored", "wslpp network restore")
	order := strings.Index(p.out.String(), "Type mirrored")
	if order < strings.Index(p.out.String(), "IMPACT") || order > strings.Index(p.out.String(), "Backup: ") {
		t.Errorf("wrong order:\n%s", p.out.String())
	}
	if err := p.set("mirrored", Options{}); err != nil || p.shutdowns != 1 {
		t.Errorf("again: %v, %d shutdowns", err, p.shutdowns)
	}
	if err := p.restore(Options{}, "restore"); err != nil || p.text() != before || p.mode != "nat" || p.shutdowns != 2 || p.phase() != wslconfig.PhaseRestored {
		t.Errorf("restore: %v %q %s %d %s\n%s", err, p.text(), p.mode, p.shutdowns, p.phase(), p.out.String())
	}
	p.wants("restore", "Every byte", "IMPACT nat")
	tree := p.tree()
	if err := p.restore(Options{}); err != nil || p.shutdowns != 2 || p.tree() != tree {
		t.Errorf("restore twice: %v", err)
	}
	p.wants("restore twice", "no network mode change")
}

// Whatever was in the file, going back gives the same bytes.
func TestRestoreIsExact(t *testing.T) {
	for _, text := range []string{"", before, "[wsl2]", "[wsl2]\n", "x", "[experimental]\r\nnetworkingMode=none", "\xff\xfe[\x00w\x00s\x00l\x002\x00]\x00\r\x00\n\x00"} {
		p := newPC(t, text)
		want := p.text()
		if err := p.set("mirrored", Options{}, "mirrored"); err != nil || p.mode != "mirrored" {
			t.Fatalf("%q: %v\n%s", text, err, p.out.String())
		}
		if err := p.restore(Options{}, "restore"); err != nil || p.text() != want {
			t.Errorf("%q: %v, now %q", text, err, p.text())
		}
	}
}

func TestNothingWrittenBeforeConfirmation(t *testing.T) {
	for name, prepare := range map[string]func(*pc){
		"wrong answer": func(p *pc) { p.input = []string{"y"} },
		"other mode":   func(p *pc) { p.input = []string{"nat"} },
		"no answer":    func(p *pc) {},
		"Ctrl+C": func(p *pc) {
			p.onQuestion = func(int) { p.cancel(); time.Sleep(20 * time.Millisecond) }
			p.input = []string{"mirrored"}
		},
		"not a terminal":  func(p *pc) { p.interactive = false; p.input = []string{"mirrored"} },
		"elevated":        func(p *pc) { p.elevated = true; p.input = []string{"mirrored"} },
		"another account": func(p *pc) { p.owner = errors.New("installed for someone else"); p.input = []string{"mirrored"} },
		"old Windows":     func(p *pc) { p.windows = "10.0.19045"; p.input = []string{"mirrored"} },
		"Windows unknown": func(p *pc) { p.windows = ""; p.input = []string{"mirrored"} },
		"unclear file": func(p *pc) {
			p.save("[wsl2]\nnetworkingMode=nat\nnetworkingMode=nat\n")
			p.input = []string{"mirrored"}
		},
		"list fails": func(p *pc) {
			p.hook = func(name string, _ int) (string, error, bool) { return "", errors.New("no WSL"), name == "list" }
			p.input = []string{"mirrored"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPC(t, before)
			prepare(p)
			tree := p.tree()
			if err := p.switcher().Set(p.context(), "mirrored", Options{}); err == nil || p.tree() != tree || p.shutdowns != 0 {
				t.Errorf("%v, %d shutdowns\n%s", err, p.shutdowns, p.tree())
			}
		})
	}
	// The file is edited while the question is open.
	p := newPC(t, before)
	p.onQuestion = func(int) { p.save(before + "\nx=1") }
	if err := p.set("mirrored", Options{}, "mirrored"); !errors.Is(err, errChanged) || p.text() != before+"\nx=1" || p.shutdowns != 0 || p.phase() != "" {
		t.Errorf("edited meanwhile: %v %q", err, p.text())
	}
}

func failure(text string) error { return errors.New(text) }

// Every step fails once. The file must end up as it was, and the output must
// say so, unless putting it back is what fails.
func TestEveryStepFails(t *testing.T) {
	step := func(command string, failing ...int) func(*pc) {
		return func(p *pc) {
			p.hook = func(name string, n int) (string, error, bool) {
				return "", failure("injected"), name == command && slices.Contains(failing, n)
			}
		}
	}
	for _, tc := range []struct {
		name      string
		prepare   func(*pc)
		shutdowns int
		text      string
		phase     string
		mode      string
		err       string
		output    []string
	}{
		{name: "lock", prepare: func(p *pc) { os.MkdirAll(filepath.Join(p.home, ".wslpp", "network-switch.lock"), 0700) }, text: before, mode: "nat", err: "nothing was changed"},
		{name: "backup", prepare: func(p *pc) { p.files.create = func(string, []byte) error { return failure("disk full") } }, text: before, mode: "nat", err: "no backup could be made: disk full"},
		{name: "record", prepare: func(p *pc) { p.files.record = func(string, []byte) error { return failure("disk full") } }, text: before, mode: "nat", err: "could not be recorded"},
		{name: "replace", prepare: func(p *pc) { p.files.replace = func(string, []byte) error { return failure("access denied") } }, text: before, phase: wslconfig.PhaseRestored, mode: "nat", err: "was not changed, and WSL was not restarted", output: []string{"access denied", ".wslconfig is unchanged"}},
		{name: "replace loses the file", prepare: func(p *pc) {
			p.files.replace = func(path string, _ []byte) error { os.Remove(path); return failure("power") }
		}, text: before, phase: wslconfig.PhaseRestored, mode: "nat", err: "was not changed", output: []string{".wslconfig is unchanged"}},
		{name: "replace writes something else", prepare: func(p *pc) {
			real, n := p.files.replace, 0
			p.files.replace = func(path string, data []byte) error {
				if n++; n == 1 {
					data = data[:10]
				}
				return real(path, data)
			}
		}, text: before, phase: wslconfig.PhaseRestored, mode: "nat", err: "was not changed", output: []string{"contains something else", ".wslconfig is unchanged"}},
		{name: "replace loses the file for good", prepare: func(p *pc) {
			real := p.files.create
			p.files.replace = func(path string, _ []byte) error { os.Remove(path); return failure("power") }
			p.files.create = func(path string, data []byte) error {
				if path == p.config() {
					return failure("still no power")
				}
				return real(path, data)
			}
		}, text: "(none)", phase: wslconfig.PhaseChanging, mode: "nat", err: "WSL was not restarted", output: []string{"IT IS MISSING", "Backup of the earlier content:", "Copy-Item -LiteralPath '", "wslpp network restore"}},
		{name: "second list", prepare: step("running", 3), text: before, phase: wslconfig.PhaseRestored, mode: "nat", err: "was not changed, and WSL was not restarted", output: []string{"Every byte is as it was before"}},
		{name: "shutdown", prepare: step("shutdown", 1), text: before, phase: wslconfig.PhaseRestored, mode: "nat", err: "back in its previous mode", output: []string{"wsl --shutdown: injected", "Every byte is as it was before"}},
		{name: "start", prepare: step("start", 1, 2, 3), shutdowns: 2, text: before, phase: wslconfig.PhaseRestored, mode: "nat", err: "WSL is back in nat mode", output: []string{"injected", "Every byte is as it was before"}},
		{name: "start fails only at first", prepare: step("start", 1, 2), shutdowns: 1, text: after, phase: wslconfig.PhaseDone, mode: "mirrored"},
		{name: "no mode in the answer", prepare: func(p *pc) {
			p.hook = func(name string, n int) (string, error, bool) { return "hello", nil, name == "start" && n <= 3 }
		}, shutdowns: 2, text: before, phase: wslconfig.PhaseRestored, mode: "nat", err: "back in nat mode", output: []string{"did not report"}},
		{name: "another mode", prepare: func(p *pc) { p.fallback = true }, shutdowns: 2, text: before, phase: wslconfig.PhaseRestored, mode: "nat", err: "back in nat mode", output: []string{"WSL: wsl: Mirrored networking mode is not supported[2J", "started in nat mode instead of mirrored"}},
		{name: "last record", prepare: func(p *pc) {
			real, n := p.files.record, 0
			p.files.record = func(path string, data []byte) error {
				if n++; n > 1 {
					return failure("disk full")
				}
				return real(path, data)
			}
		}, shutdowns: 1, text: after, phase: wslconfig.PhaseChanging, mode: "mirrored", output: []string{"could not be saved", "now uses mirrored"}},
		{name: "putting it back", prepare: func(p *pc) {
			p.fallback = true
			real, n := p.files.replace, 0
			p.files.replace = func(path string, data []byte) error {
				if n++; n > 1 {
					return failure("access denied")
				}
				return real(path, data)
			}
		}, shutdowns: 1, text: after, phase: wslconfig.PhaseChanging, mode: "nat", err: "could not be put back", output: []string{"That failed: access denied", "It has the new content, with networkingMode=mirrored", "Copy-Item", "wslpp network restore"}},
		{name: "second shutdown", prepare: func(p *pc) { step("shutdown", 2)(p); p.fallback = true }, shutdowns: 1, text: before, phase: wslconfig.PhaseRestored, mode: "nat", err: ".wslconfig is as it was before, but WSL could not be checked"},
		{name: "second start", prepare: step("start", 1, 2, 3, 4, 5, 6), shutdowns: 2, text: before, phase: wslconfig.PhaseRestored, mode: "nat", err: ".wslconfig is as it was before, but WSL could not be checked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newPC(t, before)
			tc.prepare(p)
			err := p.set("mirrored", Options{}, "mirrored")
			if (err == nil) != (tc.err == "") || err != nil && !strings.Contains(err.Error(), tc.err) {
				t.Errorf("error: %v", err)
			}
			if p.text() != tc.text || p.shutdowns != tc.shutdowns || p.mode != tc.mode {
				t.Errorf("%q, mode %s, %d shutdowns", p.text(), p.mode, p.shutdowns)
			}
			if tc.name != "lock" && p.phase() != tc.phase {
				t.Errorf("phase %q", p.phase())
			}
			p.wants(tc.name, tc.output...)
			// Whatever happened, an unfinished switch can be taken back.
			if tc.phase == wslconfig.PhaseChanging {
				p.files, p.hook, p.fallback = systemFiles(), nil, false
				if err := p.restore(Options{}, "restore"); err != nil || p.text() != before || p.mode != "nat" || p.phase() != wslconfig.PhaseRestored {
					t.Errorf("restore afterwards: %v %q %s\n%s", err, p.text(), p.mode, p.out.String())
				}
			}
		})
	}
}

func TestNoFileBefore(t *testing.T) {
	p := newPC(t, "")
	p.fallback = true
	if err := p.set("mirrored", Options{}, "mirrored"); err == nil || p.text() != "(none)" || p.shutdowns != 2 {
		t.Errorf("%v %q", err, p.text())
	}
	p.wants("created", "is created with networkingMode=mirrored", "Deleted again")
	if len(p.backups()) != 0 {
		t.Error("a backup of nothing")
	}
}

func TestInterrupted(t *testing.T) {
	p := newPC(t, before)
	p.hook = func(name string, _ int) (string, error, bool) {
		if name == "start" {
			p.cancel()
			return "", context.Canceled, true
		}
		return "", nil, false
	}
	if err := p.set("mirrored", Options{}, "mirrored"); err == nil || p.shutdowns != 1 || p.text() != after || p.phase() != wslconfig.PhaseChanging {
		t.Fatalf("%v, %d shutdowns, %s", err, p.shutdowns, p.phase())
	}
	p.wants("interrupted", "Interrupted", "It has the new content", "Backup of the earlier content", "wslpp network restore", "Copy-Item")
	p.hook = nil

	// Before the restart, Ctrl+C can still be undone without a trace.
	q := newPC(t, before)
	q.hook = func(name string, n int) (string, error, bool) {
		if name == "running" && n == 3 {
			q.cancel()
		}
		return "", nil, false
	}
	if err := q.set("mirrored", Options{}, "mirrored"); err == nil || q.shutdowns != 0 || q.text() != before || q.phase() != wslconfig.PhaseRestored {
		t.Errorf("before the restart: %v %q %s", err, q.text(), q.phase())
	}

	// The next switch notices it.
	if err := p.set("nat", Options{}, "nat"); err == nil || !strings.Contains(err.Error(), "network restore") || p.shutdowns != 1 || p.text() != after {
		t.Errorf("switch after an interrupted one: %v", err)
	}
	p.wants("next switch", "An earlier switch to mirrored was interrupted")
	// The same switch completes it, and can still go back.
	p.fallback = true
	if err := p.set("mirrored", Options{}, "mirrored"); err == nil || p.text() != before || p.phase() != wslconfig.PhaseRestored {
		t.Errorf("completing fails: %v %q", err, p.text())
	}
}

// A power failure leaves the record and one of these files.
func TestAfterPowerFailure(t *testing.T) {
	for name, found := range map[string]string{"not changed yet": before, "changed": after, "missing": "", "edited later": strings.Replace(after, "4GB", "8GB", 1)} {
		p := newPC(t, before)
		if err := p.set("mirrored", Options{NoRestart: true}, "mirrored"); err != nil {
			t.Fatal(err)
		}
		r, _ := wslconfig.LoadRecord(p.home)
		r.Phase = wslconfig.PhaseChanging
		s, _ := openStore(p.home, systemFiles())
		s.saveRecord(*r)
		os.Remove(p.config())
		if found != "" {
			p.save(found)
		}
		p.running, p.mode = nil, ""
		want := before
		if name == "edited later" {
			want = strings.Replace(before, "4GB", "8GB", 1)
		}
		if err := p.restore(Options{}, "restore"); err != nil || p.text() != want || p.mode != "nat" || p.phase() != wslconfig.PhaseRestored {
			t.Errorf("%s: %v %q %s %s\n%s", name, err, p.text(), p.mode, p.phase(), p.out.String())
		}
	}
}

func TestRestoreKeepsLaterEdits(t *testing.T) {
	p := newPC(t, "[wsl2]\nmemory=4GB\n")
	if err := p.set("mirrored", Options{}, "mirrored"); err != nil {
		t.Fatal(err)
	}
	p.save(p.text() + "swap=0\n")
	if err := p.restore(Options{}, "restore"); err != nil || p.text() != "[wsl2]\nmemory=4GB\nswap=0\n" || len(p.backups()) != 2 {
		t.Errorf("%v %q %v", err, p.text(), p.backups())
	}
	p.wants("edited", "your other edits stay", "Backup: ")

	p.set("mirrored", Options{}, "mirrored")
	p.save("[wsl2]\nnetworkingMode=nat\nnetworkingMode=nat\n")
	if err := p.restore(Options{}, "restore"); err == nil || p.shutdowns != 3 {
		t.Errorf("unclear file: %v, %d", err, p.shutdowns)
	}
	p.wants("unclear", "set more than once", "changed by another program", "Copy-Item")
}

func TestRestoreFailureDoesNotSwitchAgain(t *testing.T) {
	p := newPC(t, before)
	if err := p.set("mirrored", Options{}, "mirrored"); err != nil {
		t.Fatal(err)
	}
	p.hook = func(name string, _ int) (string, error, bool) { return "", failure("injected"), name == "start" }
	if err := p.restore(Options{}, "restore"); err == nil || p.text() != before || p.shutdowns != 2 || p.phase() != wslconfig.PhaseRestored {
		t.Errorf("%v %q %d %s", err, p.text(), p.shutdowns, p.phase())
	}
	p.wants("restore", "It has its earlier content")
}

func TestNoRestart(t *testing.T) {
	p := newPC(t, before)
	if err := p.set("mirrored", Options{NoRestart: true}, "mirrored"); err != nil || p.text() != after || p.shutdowns != 0 || p.phase() != wslconfig.PhaseWaiting {
		t.Fatalf("%v %q %d %s", err, p.text(), p.shutdowns, p.phase())
	}
	p.wants("no restart", "WSL is not restarted", "wsl --shutdown")
	if strings.Contains(p.out.String(), "UNSAVED") {
		t.Error("warns about a restart that does not happen")
	}
	// WSL still uses NAT, so going back needs no restart either.
	if err := p.restore(Options{}, "restore"); err != nil || p.text() != before || p.shutdowns != 0 || p.phase() != wslconfig.PhaseRestored {
		t.Errorf("restore: %v %q %d", err, p.text(), p.shutdowns)
	}
	if strings.Contains(p.out.String(), "IMPACT") {
		t.Error("announces a change of ports, but WSL already uses this mode")
	}
	// Asking for the same mode later does the restart, and can go back.
	p.set("mirrored", Options{NoRestart: true}, "mirrored")
	p.fallback = true
	if err := p.set("mirrored", Options{}, "mirrored"); err == nil || p.text() != before || p.shutdowns != 2 {
		t.Errorf("later restart: %v %q %d\n%s", err, p.text(), p.shutdowns, p.out.String())
	}
}

func TestSlowStart(t *testing.T) {
	slow := func(p *pc, attempts int) {
		p.timing.start, p.timing.notice = 60*time.Millisecond, 20*time.Millisecond
		p.hook = func(name string, n int) (string, error, bool) {
			if name == "start" && n <= attempts {
				time.Sleep(90 * time.Millisecond)
				return "", context.DeadlineExceeded, true
			}
			return "", nil, false
		}
	}
	p := newPC(t, before)
	slow(p, 2)
	if err := p.set("mirrored", Options{}, "mirrored", "", ""); err != nil || p.shutdowns != 1 || p.mode != "mirrored" {
		t.Errorf("keep waiting: %v, %d shutdowns\n%s", err, p.shutdowns, p.out.String())
	}
	p.wants("slow", "Still waiting", "Press Enter to keep waiting")
	p = newPC(t, before)
	slow(p, 1)
	if err := p.set("mirrored", Options{}, "mirrored", "restore"); err == nil || p.shutdowns != 2 || p.text() != before {
		t.Errorf("go back: %v, %d shutdowns", err, p.shutdowns)
	}
	p = newPC(t, before)
	slow(p, 1)
	if err := p.set("mirrored", Options{Yes: true}); err == nil || p.shutdowns != 2 || p.text() != before || strings.Contains(p.out.String(), "Press Enter") {
		t.Errorf("--yes: %v, %d shutdowns", err, p.shutdowns)
	}
}

// Before the confirmation too, WSL may take half a minute to answer.
func TestFirstReadIsPatient(t *testing.T) {
	p := newPC(t, before)
	s := p.switcher()
	shortest := map[string]time.Duration{}
	s.WSL = func(ctx context.Context, args ...string) (string, string, error) {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Errorf("%q has no time limit", args)
		}
		left := time.Until(deadline)
		if known, seen := shortest[args[0]]; !seen || left < known {
			shortest[args[0]] = left
		}
		return p.wsl(ctx, args...)
	}
	if err := s.Set(p.context(), "mirrored", Options{}); !errors.Is(err, errDeclined) {
		t.Fatal(err)
	}
	if _, err := Version(context.Background(), func(ctx context.Context, args ...string) (string, string, error) {
		deadline, _ := ctx.Deadline()
		shortest[args[0]] = time.Until(deadline)
		return "WSL version: 2.4.11.0", "", nil
	}); err != nil {
		t.Fatal(err)
	}
	for command, want := range map[string]time.Duration{"--list": 10 * time.Second, "--version": 10 * time.Second, "--distribution": 40 * time.Second} {
		if shortest[command] < want {
			t.Errorf("%s: only %s", command, shortest[command])
		}
	}
}

func TestNewDistributionAsksAgain(t *testing.T) {
	start := func(p *pc) { p.onQuestion = func(n int) { p.running = []string{"Ubuntu", "Debian"} } }
	p := newPC(t, before)
	start(p)
	if err := p.set("mirrored", Options{}, "mirrored", "no"); err == nil || p.shutdowns != 0 || p.text() != before {
		t.Errorf("declined: %v, %d shutdowns, %q", err, p.shutdowns, p.text())
	}
	p.wants("declined", "started in the meantime", "- Debian", "Every byte is as it was before")
	p = newPC(t, before)
	start(p)
	if err := p.set("mirrored", Options{}, "mirrored", "mirrored"); err != nil || p.shutdowns != 1 {
		t.Errorf("confirmed: %v", err)
	}
	p.wants("confirmed", "were not started again:\n  - Debian")
}

func TestYesAndStopped(t *testing.T) {
	p := newPC(t, before)
	p.interactive, p.running = false, nil
	if err := p.set("mirrored", Options{Yes: true}); err != nil || p.mode != "mirrored" || p.shutdowns != 1 {
		t.Errorf("%v\n%s", err, p.out.String())
	}
	p.wants("stopped", "Running now: no distribution")
}

// WSL uses the wanted mode already and only the file disagrees.
func TestNoNeedlessRestart(t *testing.T) {
	p := newPC(t, before)
	p.mode = "mirrored"
	if err := p.set("mirrored", Options{}, "mirrored"); err != nil || p.shutdowns != 0 || p.text() != after || p.phase() != wslconfig.PhaseDone {
		t.Errorf("%v %d %q", err, p.shutdowns, p.text())
	}
	p.wants("in use", "already uses this mode")
}

func TestKeepsThreeBackups(t *testing.T) {
	p := newPC(t, before)
	other := filepath.Join(p.home, ".wslconfig.wslpp-mine.bak")
	os.WriteFile(other, nil, 0600)
	for i := range 6 {
		if err := p.set(Modes[i%2], Options{NoRestart: true, Yes: true}); err != nil {
			t.Fatalf("%v\n%s", err, p.out.String())
		}
		time.Sleep(2 * time.Millisecond)
	}
	r, _ := wslconfig.LoadRecord(p.home)
	if found := p.backups(); len(found) != keepBackups+1 || !slices.Contains(found, r.Backup) || !slices.Contains(found, other) {
		t.Errorf("%v, record %s", found, r.Backup)
	}
}

func TestOneSwitchAtATime(t *testing.T) {
	p := newPC(t, before)
	s, _ := openStore(p.home, systemFiles())
	release, err := s.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := p.set("mirrored", Options{}, "mirrored"); err == nil || !strings.Contains(err.Error(), "another network mode switch") || p.text() != before {
		t.Errorf("%v", err)
	}
}

func TestLink(t *testing.T) {
	p := newPC(t, "")
	real := filepath.Join(t.TempDir(), "dotfiles-wslconfig")
	os.WriteFile(real, []byte(before), 0600)
	if err := os.Symlink(real, p.config()); err != nil {
		t.Skip(err)
	}
	if err := p.set("mirrored", Options{}, "mirrored"); err != nil || p.text() != after {
		t.Fatalf("%v %q", err, p.text())
	}
	if info, _ := os.Lstat(p.config()); info.Mode()&fs.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if err := p.restore(Options{}, "restore"); err != nil || p.text() != before {
		t.Errorf("%v %q", err, p.text())
	}
	os.Remove(real)
	if err := p.set("mirrored", Options{}, "mirrored"); err == nil || !strings.Contains(err.Error(), "cannot be followed") {
		t.Errorf("dangling: %v", err)
	}
}

// A replaced file whose access rights could not be put back is still a
// successful change, but the user must hear about it.
func TestAccessRightsNotKept(t *testing.T) {
	p := newPC(t, before)
	replace := p.files.replace
	p.files.replace = func(path string, data []byte) error {
		if err := replace(path, data); err != nil {
			return err
		}
		return &accessError{errors.New("odd rights")}
	}
	if err := p.set("mirrored", Options{}, "mirrored"); err != nil || p.text() != after || p.mode != "mirrored" || strings.Count(p.out.String(), "odd rights") != 1 || !strings.Contains(p.out.String(), "icacls") {
		t.Errorf("%v %q\n%s", err, p.text(), p.out.String())
	}
}
