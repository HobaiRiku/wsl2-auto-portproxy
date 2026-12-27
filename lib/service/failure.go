package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// EntryError means a running distribution did not run a command. Each attempt
// can hold up WSL for half a minute, so callers should not repeat it quickly.
type EntryError struct {
	Distro string
	Err    error
}

func (e *EntryError) Error() string {
	return fmt.Sprintf("cannot run a command in WSL distribution %q: %v", e.Distro, e.Err)
}
func (e *EntryError) Unwrap() error { return e.Err }

// CodeEntryTimeout is Snapshot.ErrorCode when WSL gave no answer in time. The
// web interface translates it; Hint is the same advice for the command line.
const CodeEntryTimeout = "entry-timeout"

var hints = map[string]string{
	CodeEntryTimeout: "WSL is running but does not answer wslpp. WSL may be stuck, which can affect other windows too. To try to fix this, save your work in WSL, run `wsl --shutdown`, then start WSL again. wslpp retries less often until it can read WSL, and checks again soon after WSL restarts.",
}

var errEntryTimeout = errors.New("no answer from WSL")

// entryTimeoutCode is WSAETIMEDOUT as an HRESULT. WSL translates the message
// around it, but not the code.
const entryTimeoutCode = "0x8007274c"

func entryError(distro string, err error, timeout time.Duration) error {
	return &EntryError{Distro: distro, Err: entryCause(err, timeout)}
}

func entryCause(err error, timeout time.Duration) error {
	if strings.Contains(strings.ToLower(err.Error()), entryTimeoutCode) {
		return fmt.Errorf("%w: %w", errEntryTimeout, err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	// Exceeding the short limit is no sign of a lasting problem.
	if timeout < patientTimeout {
		return fmt.Errorf("no answer within %s: %w", timeout, err)
	}
	return fmt.Errorf("%w within %s: %w", errEntryTimeout, timeout, err)
}

// Fail records why the scan failed, with advice when there is any.
func (s *Snapshot) Fail(err error) {
	s.Error, s.ErrorCode = err.Error(), ""
	if errors.Is(err, errEntryTimeout) {
		s.ErrorCode = CodeEntryTimeout
	}
	s.Hint = hints[s.ErrorCode]
}
