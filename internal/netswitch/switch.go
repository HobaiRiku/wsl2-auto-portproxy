// Package netswitch changes the WSL network mode: it edits .wslconfig, restarts
// WSL, checks the result and goes back when that fails. Nothing is written
// before the user has confirmed, and every way out says what .wslconfig
// contains and where its backup is.
package netswitch

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/netmode"
	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/wslconfig"
	"github.com/HobaiRiku/wsl2-auto-portproxy/lib/service"
)

// Modes are the modes that can be asked for.
var Modes = []string{"mirrored", "nat"}

type Options struct {
	Distro    string // empty means the default distribution
	NoRestart bool
	Yes       bool
}

// Switcher holds everything outside this package that a switch depends on.
type Switcher struct {
	In          io.Reader
	Out         io.Writer
	Interactive bool
	Elevated    func() (bool, error)
	Owner       func() error // refuses an account that does not own the installed wslpp
	Profile     func() (string, error)
	WSL         WSL
	Check       func(service.Snapshot) netmode.Report
	// Impact describes what the new mode means for the ports.
	Impact func(mode string, state service.Snapshot) []string

	files  fileOperations
	timing timing
	reader *bufio.Reader
}

type timing struct {
	shutdown time.Duration
	start    time.Duration // for WSL to start and report its mode
	notice   time.Duration // between signs of life while waiting
	retry    time.Duration
}

// WSL was seen to need about half a minute to let a command into a running
// distribution. A cold start comes on top of that, so a minute is too little:
// the switch would be undone, with a second restart, only for being slow.
var defaultTiming = timing{shutdown: 2 * time.Minute, start: 3 * time.Minute, notice: 30 * time.Second, retry: 3 * time.Second}

var (
	errDeclined    = errors.New("not confirmed; nothing was changed")
	errInterrupted = errors.New("interrupted")
	errGivenUp     = errors.New("WSL did not answer, and you chose to go back")
	errSlow        = errors.New("WSL did not answer in time")
)

const elevatedText = `this command does not run with administrator rights, and does not need them.
An elevated window can belong to another account, whose .wslconfig would then be changed instead of yours.
Open a normal terminal and run the command there`

// change is one planned switch.
type change struct {
	mode     string // asked for; empty when restoring to an unknown mode
	word     string // to be typed as confirmation
	state    service.Snapshot
	running  []string
	from, to content
	accept   []string          // modes that count as success; empty means any
	record   *wslconfig.Record // what can be undone, nil when nothing can
	previous *wslconfig.Record // the record on disk
	restart  bool
	undo     bool // go back when it fails
}

func (s *Switcher) prepare() {
	if s.files.replace == nil {
		s.files = systemFiles()
	}
	if s.timing == (timing{}) {
		s.timing = defaultTiming
	}
	s.reader = bufio.NewReader(s.In)
}

// scanner waits as long as WSL needs, because the user is waiting for the answer.
func (s *Switcher) scanner() service.Scanner {
	return service.Scanner{Runner: runner{s.WSL}}.Patient()
}

func (s *Switcher) say(format string, args ...any) { fmt.Fprintf(s.Out, format+"\n", args...) }

// open does the checks that come before anything else, and reads the state.
func (s *Switcher) open(ctx context.Context, o Options) (*store, change, error) {
	s.prepare()
	var c change
	elevated, err := s.Elevated()
	if err != nil {
		return nil, c, err
	}
	if elevated {
		return nil, c, errors.New(elevatedText)
	}
	if err := s.Owner(); err != nil {
		return nil, c, err
	}
	if !s.Interactive && !o.Yes {
		return nil, c, errors.New("this needs a confirmation, but the input is not a terminal; add --yes to go ahead without asking")
	}
	profile, err := s.Profile()
	if err != nil {
		return nil, c, err
	}
	files, err := openStore(profile, s.files)
	if err != nil {
		return nil, c, err
	}
	files.warn = func(err error) {
		s.say("Note: the content of .wslconfig is right, but its owner or access rights are not exactly as before: %s\nCompare them with those of another file in the same folder: icacls %s", plain(err.Error()), quote(files.path))
	}
	if c.from, err = files.read(); err != nil {
		return nil, c, err
	}
	if c.previous, err = wslconfig.LoadRecord(profile); err != nil {
		return nil, c, err
	}
	scanner := s.scanner()
	c.state, err = scanner.Scan(ctx, o.Distro)
	if err != nil && c.state.State != "running" {
		return nil, c, fmt.Errorf("cannot find the WSL distribution to check the result with: %w", err)
	}
	if err != nil {
		s.say("Note: the current network mode could not be read: %s", plain(err.Error()))
		c.state.Error = err.Error()
	}
	c.running, err = scanner.Running(ctx)
	if err != nil {
		return nil, c, fmt.Errorf("cannot list the running distributions: %w", err)
	}
	return files, c, nil
}

// effective is the mode in use, or nothing when it is not certain.
func effective(state service.Snapshot) string {
	if state.State != "running" || state.ModeInferred || state.NetworkMode == "unknown" {
		return ""
	}
	return state.NetworkMode
}

// Set switches to a mode.
func (s *Switcher) Set(ctx context.Context, mode string, o Options) error {
	if !slices.Contains(Modes, mode) {
		return fmt.Errorf("unknown mode %q: use mirrored or nat", mode)
	}
	files, c, err := s.open(ctx, o)
	if err != nil {
		return err
	}
	if mode == "mirrored" {
		if problem := s.Check(c.state).MirroredProblem(); problem != "" {
			return errors.New(problem)
		}
	}
	c.mode, c.word, c.accept = mode, mode, []string{mode}
	old := c.previous
	ours := old != nil && old.Mode == mode && old.Phase != wslconfig.PhaseRestored && old.Phase != wslconfig.PhaseRestoring && c.from.hash() == old.After
	untouched := old != nil && c.from.hash() == old.Before
	if old != nil && old.Unfinished() && !ours && !untouched {
		s.say("An earlier switch to %s was interrupted.", old.Mode)
		s.describe(files, *old)
		return errors.New("go back first with: wslpp network restore")
	}
	e, err := wslconfig.SetMode(c.from.data, mode)
	var manual *wslconfig.ManualError
	if errors.As(err, &manual) {
		return fmt.Errorf("%s was not changed, because it is not safe to edit automatically.\n  %w\nEdit it yourself so that networkingMode=%s is set exactly once, below [wsl2]. Then run: wsl --shutdown", files.link, manual, mode)
	}
	if err != nil {
		return err
	}
	c.to = content{data: e.Data, exists: true}
	if !e.Changed() {
		c.to = c.from
	}
	inUse := effective(c.state) == mode
	if !e.Changed() && inUse && !(ours && old.Unfinished()) {
		s.say("WSL already uses %s, and .wslconfig says so too. Nothing to do.", mode)
		return nil
	}
	stopped := c.state.State == "stopped" && len(c.running) == 0
	if !e.Changed() && (o.NoRestart || stopped) && !(ours && old.Unfinished()) {
		s.say(".wslconfig already sets %s. WSL uses it the next time it starts; to restart it now, run: wsl --shutdown", mode)
		return nil
	}
	c.restart = !o.NoRestart && !inUse
	if e.Changed() {
		c.record = &wslconfig.Record{
			Mode: mode, Path: files.path, Existed: c.from.exists, Before: c.from.hash(), After: c.to.hash(),
			HadMode: !e.Added, OldMode: e.Old, Effective: effective(c.state),
		}
	}
	if ours && !e.Changed() {
		kept := *old
		c.record = &kept
	}
	c.undo = c.record != nil

	s.say("This changes the WSL network mode to %s, for all your WSL 2 distributions.\n", mode)
	s.sayEdit(files, e, c.from.exists, mode)
	s.sayRestart(c, o)
	s.sayImpact(mode, c.state)
	if c.restart && c.undo {
		s.say("\nIf WSL does not start in %s mode, .wslconfig is put back and WSL is restarted once more.", mode)
	}
	return s.carryOut(ctx, files, c, o, wslconfig.PhaseChanging)
}

// Restore takes back the last change made by Set.
func (s *Switcher) Restore(ctx context.Context, o Options) error {
	files, c, err := s.open(ctx, o)
	if err != nil {
		return err
	}
	old := c.previous
	if old == nil || old.Phase == wslconfig.PhaseRestored {
		s.say("There is no network mode change by wslpp to take back.")
		return nil
	}
	if old.Path != files.path {
		s.describe(files, *old)
		return fmt.Errorf("the change was made to %s, but .wslconfig is now %s", old.Path, files.path)
	}
	to, edited, err := files.undoing(*old, c.from)
	if err != nil {
		s.say("wslpp cannot put .wslconfig back by itself: %s", plain(err.Error()))
		s.describe(files, *old)
		return errors.New("nothing was changed")
	}
	record := *old
	c.to, c.record, c.word = to, &record, "restore"
	c.accept = expected(*old)
	c.mode = "the previous mode"
	if len(c.accept) > 0 {
		c.mode = c.accept[0]
	}
	c.restart = !o.NoRestart && !slices.Contains(c.accept, effective(c.state))

	s.say("This takes back the switch to %s, for all your WSL 2 distributions.\n", old.Mode)
	switch {
	case c.from.equal(c.to):
		s.say(".wslconfig already has its earlier content.")
	case edited:
		s.say(".wslconfig was edited after the switch, so only networkingMode goes back and your other edits stay:\n  %s", files.link)
	case !c.to.exists:
		s.say("There was no .wslconfig before, so this file is deleted:\n  %s", files.link)
	default:
		s.say("Every byte of .wslconfig goes back to how it was:\n  %s", files.link)
	}
	s.sayRestart(c, o)
	if len(c.accept) > 0 {
		s.sayImpact(c.accept[0], c.state)
	}
	return s.carryOut(ctx, files, c, o, wslconfig.PhaseRestoring)
}

// expected lists the modes WSL may have once the change is undone: the one set
// in the old file, and the one it was using, which can differ. Nothing means
// that any mode is right.
func expected(r wslconfig.Record) []string {
	var out []string
	if r.HadMode {
		mode := strings.ToLower(r.OldMode)
		if !service.KnownNetworkMode(mode) {
			mode = "nat" // what WSL does with a value it does not know
		}
		out = append(out, mode)
	}
	if r.Effective != "" && !slices.Contains(out, r.Effective) {
		out = append(out, r.Effective)
	}
	if !r.HadMode && r.Effective == "" {
		return nil
	}
	return out
}

func (s *Switcher) sayEdit(files *store, e wslconfig.Edit, existed bool, mode string) {
	text := fmt.Sprintf("In %s, line %d changes: networkingMode goes from %q to %q. Nothing else changes, and a backup is kept.", files.link, e.Line, plain(e.Old), mode)
	if e.Added {
		text = fmt.Sprintf("In %s, networkingMode=%s is added as line %d. Nothing else changes, and a backup is kept.", files.link, mode, e.Line)
	}
	if !existed {
		text = fmt.Sprintf("%s is created with networkingMode=%s.", files.link, mode)
	}
	if !e.Changed() {
		text = fmt.Sprintf("%s already says networkingMode=%s and is not changed.", files.link, mode)
	}
	s.say("%s", text)
	if files.link != files.path && e.Changed() {
		s.say("That is a link; the file itself is %s", files.path)
	}
}

func (s *Switcher) sayRestart(c change, o Options) {
	if !c.restart {
		text := "WSL is not restarted, because it already uses this mode."
		if o.NoRestart {
			text = "WSL is not restarted. It keeps its current mode until it is."
		}
		s.say("\n%s", text)
		return
	}
	s.say("\nWSL is then restarted with wsl --shutdown. That ends every distribution, with all services, terminals, containers and remote editor sessions in it. UNSAVED WORK IS LOST.")
	s.sayRunning("Running now:", c.running)
	s.say("Afterwards only %s is started again, to check the mode.", c.state.Distro)
}

// sayImpact is silent when WSL uses the mode already: no port changes then.
func (s *Switcher) sayImpact(mode string, state service.Snapshot) {
	if effective(state) == mode {
		return
	}
	for _, line := range s.Impact(mode, state) {
		s.say("%s", plain(line))
	}
}

func (s *Switcher) sayRunning(title string, names []string) {
	if len(names) == 0 {
		s.say("%s no distribution", title)
		return
	}
	s.say("%s", title)
	for _, name := range names {
		note := ""
		if isDocker(name) {
			note = " (Docker Desktop: its containers stop, and it may have to be restarted by hand)"
		}
		s.say("  - %s%s", plain(name), note)
	}
}

func isDocker(name string) bool { return strings.HasPrefix(strings.ToLower(name), "docker-desktop") }

// carryOut asks, writes, restarts and checks. The confirmation is the border:
// nothing is written before it.
func (s *Switcher) carryOut(ctx context.Context, files *store, c change, o Options, phase string) error {
	s.say("")
	if err := s.confirm(ctx, c.word, o); err != nil {
		return err
	}
	release, err := files.lock()
	if err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	defer release()
	if err := s.unchangedSince(files, c); err != nil {
		return fmt.Errorf("nothing was changed: %w; run the command again", err)
	}
	if err := s.write(files, &c, phase); err != nil {
		return err
	}
	if !c.restart {
		return s.finishWithoutRestart(files, c, phase, o)
	}
	return s.restartAndCheck(ctx, files, c, o, phase)
}

func (s *Switcher) unchangedSince(files *store, c change) error {
	now, err := files.read()
	if err != nil {
		return err
	}
	if !now.equal(c.from) {
		return errChanged
	}
	record, err := wslconfig.LoadRecord(files.profile)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(record, c.previous) {
		return errors.New("another network mode switch ran in the meantime")
	}
	return nil
}

// write makes the backup and the record, and only then touches the file.
func (s *Switcher) write(files *store, c *change, phase string) error {
	if c.record == nil {
		return nil
	}
	changes := !c.from.equal(c.to)
	unusual := phase == wslconfig.PhaseRestoring && c.from.hash() != c.record.After
	if changes && c.from.exists && (phase == wslconfig.PhaseChanging || unusual) {
		backup, err := files.backup(c.from, time.Now())
		if err != nil {
			return fmt.Errorf(".wslconfig was not changed, because no backup could be made: %w", err)
		}
		s.say("Backup: %s", backup)
		if phase == wslconfig.PhaseChanging {
			c.record.Backup = backup
		}
	}
	if changes && phase == wslconfig.PhaseChanging {
		c.record.Started = time.Now().Round(0)
	}
	c.record.Phase = phase
	if err := files.saveRecord(*c.record); err != nil {
		return fmt.Errorf(".wslconfig was not changed, because the switch could not be recorded: %w", err)
	}
	if !changes {
		return nil
	}
	err := files.write(c.from, c.to)
	if err == nil {
		s.say("Changed: %s", files.link)
		return nil
	}
	if errors.Is(err, errChanged) {
		s.forget(files, c)
		return fmt.Errorf("nothing was changed: %w; run the command again", err)
	}
	s.say("Changing .wslconfig failed: %s", plain(err.Error()))
	// The file decides what to do, not the error: it may have been replaced,
	// or even be missing.
	now, readErr := files.read()
	if readErr == nil && !now.equal(c.from) {
		if files.write(now, c.from) == nil {
			now = c.from
		}
	}
	if readErr == nil && now.equal(c.from) {
		s.forget(files, c)
		s.say(".wslconfig is unchanged: %s", files.link)
		return errors.New("the network mode was not changed, and WSL was not restarted")
	}
	s.describe(files, *c.record)
	return errors.New("the network mode was not changed, and WSL was not restarted")
}

// forget puts the previous record back when the file was not changed after all.
func (s *Switcher) forget(files *store, c *change) {
	record := *c.record
	record.Phase = wslconfig.PhaseRestored
	if c.previous != nil {
		record = *c.previous
	}
	s.note(files.saveRecord(record))
}

func (s *Switcher) note(err error) {
	if err != nil {
		s.say("Note: the state of the switch could not be saved, so wslpp may report it as interrupted: %s", plain(err.Error()))
	}
}

func (s *Switcher) finish(files *store, c change, phase string) {
	if c.record == nil {
		return
	}
	c.record.Phase = phase
	s.note(files.saveRecord(*c.record))
	files.prune(c.record.Backup)
}

func (s *Switcher) finishWithoutRestart(files *store, c change, phase string, o Options) error {
	if phase == wslconfig.PhaseRestoring {
		s.finish(files, c, wslconfig.PhaseRestored)
		s.say("Done.")
	} else {
		s.finish(files, c, map[bool]string{true: wslconfig.PhaseWaiting, false: wslconfig.PhaseDone}[o.NoRestart])
		s.say("Done. To go back, run: wslpp network restore")
	}
	if o.NoRestart {
		s.say("WSL uses the new setting after a restart. Save your work in WSL, then run: wsl --shutdown\nCheck the result with: wslpp network status")
	}
	return nil
}

// restartAndCheck is the part that ends the user's work in WSL.
func (s *Switcher) restartAndCheck(ctx context.Context, files *store, c change, o Options, phase string) error {
	before, err := s.askAgain(ctx, c, o)
	if err != nil {
		s.say("WSL was not restarted: %s", plain(err.Error()))
		if c.undo {
			return s.goBack(ctx, files, c, notRestarted)
		}
		s.describe(files, recordOf(c, files))
		return errors.New("WSL was not restarted, so it keeps its current mode for now")
	}
	c.running = before
	if err := s.shutdown(ctx); err != nil {
		return s.failed(ctx, files, c, phase, maybeRestarted, err)
	}
	mode, err := s.verify(ctx, c, s.Interactive && !o.Yes && c.undo)
	if err != nil {
		return s.failed(ctx, files, c, phase, restarted, err)
	}
	done := wslconfig.PhaseDone
	if phase == wslconfig.PhaseRestoring {
		done = wslconfig.PhaseRestored
	}
	s.finish(files, c, done)
	s.say("\nDone: WSL now uses %s.", mode)
	s.sayOthers(c)
	if phase == wslconfig.PhaseChanging {
		if c.record != nil {
			s.say("If something does not work, such as a VPN, go back with: wslpp network restore")
		}
		s.say("To see which ports other devices can use, run: wslpp port list")
	}
	return nil
}

func (s *Switcher) sayOthers(c change) {
	others := slices.DeleteFunc(slices.Clone(c.running), func(name string) bool { return strings.EqualFold(name, c.state.Distro) })
	if len(others) > 0 {
		s.sayRunning("These were running before and were not started again:", others)
	}
}

// askAgain lists the distributions once more right before they are ended, and
// asks again when the user has not seen all of them.
func (s *Switcher) askAgain(ctx context.Context, c change, o Options) ([]string, error) {
	now, err := s.scanner().Running(ctx)
	if ctx.Err() != nil {
		return nil, errInterrupted
	}
	if err != nil {
		return nil, fmt.Errorf("cannot list the running distributions: %w", err)
	}
	added := slices.DeleteFunc(slices.Clone(now), func(name string) bool { return slices.Contains(c.running, name) })
	if len(added) == 0 {
		return now, nil
	}
	s.sayRunning("These have started in the meantime and end too:", added)
	if err := s.confirm(ctx, c.word, o); err != nil {
		return nil, errors.New("not confirmed")
	}
	return now, nil
}

func (s *Switcher) shutdown(ctx context.Context) error {
	s.say("Stopping WSL...")
	// Ctrl+C takes effect after this step, not in the middle of it.
	limited, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timing.shutdown)
	defer cancel()
	stdout, stderr, err := s.WSL(limited, "--shutdown")
	if err != nil {
		return commandError("--shutdown", stdout, stderr, err)
	}
	return nil
}

const modeScript = `w=$(wslinfo --networking-mode 2>/dev/null || /usr/lib/wsl/wslinfo --networking-mode 2>/dev/null); m=; for l in $w; do m=$l; done; echo "@@mode $m"`

// verify starts the distribution and reads the mode WSL really uses.
func (s *Switcher) verify(ctx context.Context, c change, ask bool) (string, error) {
	s.say("Starting %s to check the mode. This can take a minute or more...", c.state.Distro)
	for {
		mode, err := s.readMode(ctx, c.state.Distro)
		if ctx.Err() != nil {
			return "", errInterrupted
		}
		if errors.Is(err, errSlow) && ask {
			answer, askErr := s.ask(ctx, fmt.Sprintf("WSL has not answered for %s. Press Enter to keep waiting, or type restore to go back: ", s.timing.start))
			if ctx.Err() != nil {
				return "", errInterrupted
			}
			if askErr != nil || strings.EqualFold(answer, "restore") {
				return "", errGivenUp
			}
			continue
		}
		if err != nil {
			return "", err
		}
		if len(c.accept) > 0 && !slices.Contains(c.accept, mode) {
			return "", fmt.Errorf("WSL started in %s mode instead of %s", mode, c.accept[0])
		}
		return mode, nil
	}
}

// readMode waits as long as one command takes: stopping it and trying again
// would only start the wait anew. Commands that fail at once are repeated.
func (s *Switcher) readMode(ctx context.Context, distro string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timing.start)
	defer cancel()
	type result struct {
		mode, warnings string
		err            error
	}
	done := make(chan result, 1)
	go func() {
		var last error
		for try := range 3 {
			if try > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(s.timing.retry):
				}
			}
			if ctx.Err() != nil {
				break
			}
			stdout, stderr, err := s.WSL(ctx, "--distribution", distro, "--exec", "sh", "-c", modeScript)
			if ctx.Err() != nil {
				break
			}
			mode := ""
			if err == nil {
				mode, err = parseMode(stdout)
			}
			if err == nil {
				done <- result{mode, stdout + "\n" + stderr, nil}
				return
			}
			last = commandError("--exec", stdout, stderr, err)
		}
		if ctx.Err() != nil {
			last = errSlow
		}
		done <- result{err: last}
	}()
	started := time.Now()
	ticker := time.NewTicker(s.timing.notice)
	defer ticker.Stop()
	for {
		select {
		case r := <-done:
			s.sayWarnings(r.warnings)
			return r.mode, r.err
		case <-ticker.C:
			s.say("Still waiting for WSL (%s)...", time.Since(started).Round(time.Second))
		}
	}
}

func parseMode(stdout string) (string, error) {
	for _, line := range strings.Split(stdout, "\n") {
		if text, ok := strings.CutPrefix(strings.TrimSpace(line), "@@mode"); ok {
			mode := strings.ToLower(strings.TrimSpace(text))
			if mode == "" {
				return "nat", nil // no wslinfo: this WSL is older than the other modes
			}
			if service.KnownNetworkMode(mode) {
				return mode, nil
			}
			return "", fmt.Errorf("WSL reported an unknown network mode %q", mode)
		}
	}
	return "", errors.New("WSL did not report its network mode")
}

// sayWarnings shows what WSL printed besides the answer, such as the reason
// for not using mirrored mode.
func (s *Switcher) sayWarnings(output string) {
	for _, line := range strings.Split(output, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "@@mode") {
			s.say("  WSL: %s", plain(line))
		}
	}
}

// How far a switch had got when it failed.
type progress int

const (
	notRestarted progress = iota
	maybeRestarted
	restarted
)

func (s *Switcher) failed(ctx context.Context, files *store, c change, phase string, at progress, cause error) error {
	if errors.Is(cause, errInterrupted) || ctx.Err() != nil {
		s.say("\nInterrupted. WSL was told to stop, and its new network mode was not checked.")
		s.describe(files, recordOf(c, files))
		return errors.New("the switch was interrupted; check the mode with: wslpp network status")
	}
	s.say("\n%s", plain(capital(cause.Error())))
	if c.undo {
		return s.goBack(ctx, files, c, at)
	}
	// Going back to what was just taken back would help nobody.
	if phase == wslconfig.PhaseRestoring {
		s.finish(files, c, wslconfig.PhaseRestored)
	}
	s.describe(files, recordOf(c, files))
	return errors.New("the mode WSL uses could not be confirmed; check it with: wslpp network status")
}

// goBack undoes the change after a failure. It runs to its end even when
// Ctrl+C is pressed, except for the final check.
func (s *Switcher) goBack(ctx context.Context, files *store, c change, at progress) error {
	s.say("Putting .wslconfig back...")
	back, err := s.undo(files, *c.record)
	if err != nil {
		s.say("That failed: %s", plain(err.Error()))
		s.describe(files, *c.record)
		return errors.New("the switch failed, and .wslconfig could not be put back; follow the steps above")
	}
	s.finish(files, c, wslconfig.PhaseRestored)
	s.say("%s: %s", back, files.link)
	if at == notRestarted {
		return errors.New("the network mode was not changed, and WSL was not restarted")
	}
	c.accept = expected(*c.record)
	failed := errors.New("the switch failed. .wslconfig is as it was before, but WSL could not be checked; run wsl --shutdown, open WSL, then run: wslpp network status")
	if at == maybeRestarted {
		// The shutdown failed, so WSL may never have left its old mode.
		if _, err := s.verify(ctx, c, false); err == nil {
			return errors.New("the switch failed; WSL is back in its previous mode")
		}
	}
	if ctx.Err() != nil {
		return failed
	}
	if err := s.shutdown(ctx); err != nil {
		s.say("%s", plain(capital(err.Error())))
		return failed
	}
	mode, err := s.verify(ctx, c, false)
	if err != nil {
		s.say("%s", plain(capital(err.Error())))
		return failed
	}
	s.sayOthers(c)
	return fmt.Errorf("the switch failed; WSL is back in %s mode with the earlier .wslconfig", mode)
}

// undo puts the file back and says how.
func (s *Switcher) undo(files *store, r wslconfig.Record) (string, error) {
	now, err := files.read()
	if err != nil {
		return "", err
	}
	to, edited, err := files.undoing(r, now)
	if err != nil {
		return "", err
	}
	if err := files.write(now, to); err != nil {
		return "", err
	}
	if edited {
		return "Another program edited the file too, so only networkingMode went back", nil
	}
	if !to.exists {
		return "Deleted again, as there was no .wslconfig before", nil
	}
	return "Every byte is as it was before", nil
}

func recordOf(c change, files *store) wslconfig.Record {
	if c.record != nil {
		return *c.record
	}
	hash := c.from.hash()
	return wslconfig.Record{Mode: c.mode, Path: files.path, Existed: c.from.exists, Before: hash, After: hash, Phase: wslconfig.PhaseRestored}
}

// describe says what .wslconfig contains right now, from the file itself, and
// how to go back with and without wslpp.
func (s *Switcher) describe(files *store, r wslconfig.Record) {
	now, err := files.read()
	state := "It was changed by another program as well."
	switch {
	case err != nil:
		state = "It cannot be read: " + err.Error()
	case now.hash() == r.Before && r.Existed:
		state = "It has its earlier content."
	case now.hash() == r.Before:
		state = "It does not exist, as before."
	case !now.exists:
		state = "IT IS MISSING."
	case now.hash() == r.After:
		state = "It has the new content, with networkingMode=" + r.Mode + "."
	}
	s.say("\n.wslconfig: %s\n  %s", files.link, plain(state))
	if r.Backup != "" {
		s.say("Backup of the earlier content:\n  %s", r.Backup)
	}
	if err == nil && now.hash() == r.Before {
		return
	}
	s.say("To go back, run: wslpp network restore\nOr by hand, in PowerShell:")
	command := "Remove-Item -LiteralPath " + quote(files.path)
	if r.Existed {
		command = "Copy-Item -LiteralPath " + quote(r.Backup) + " -Destination " + quote(files.path)
	}
	s.say("  %s\n  wsl --shutdown", command)
}

func quote(path string) string { return "'" + strings.ReplaceAll(path, "'", "''") + "'" }

func (s *Switcher) confirm(ctx context.Context, word string, o Options) error {
	if o.Yes {
		return nil
	}
	answer, err := s.ask(ctx, fmt.Sprintf("Type %s to continue: ", word))
	if err != nil || !strings.EqualFold(answer, word) {
		return errDeclined
	}
	return nil
}

// ask reads one line. It gives up when the context ends, because Ctrl+C does
// not end the read by itself.
func (s *Switcher) ask(ctx context.Context, question string) (string, error) {
	fmt.Fprint(s.Out, question)
	type line struct {
		text string
		err  error
	}
	read := make(chan line, 1)
	go func() {
		text, err := s.reader.ReadString('\n')
		read <- line{text, err}
	}()
	select {
	case <-ctx.Done():
		fmt.Fprintln(s.Out)
		return "", ctx.Err()
	case l := <-read:
		if l.err != nil && l.text == "" {
			fmt.Fprintln(s.Out)
			// Ctrl+C can end the read just before it ends the context.
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
			return "", l.err
		}
		return strings.TrimSpace(l.text), nil
	}
}

func capital(text string) string {
	if text == "" || strings.HasPrefix(text, "wsl") {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

// plain drops control characters: names and messages come from other programs.
func plain(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, text)
}
