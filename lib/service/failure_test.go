package service

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type entryRunner struct {
	fixtureRunner
	err error
}

func (r *entryRunner) Output(ctx context.Context, args ...string) ([]byte, error) {
	if args[0] == "--distribution" {
		return nil, r.err
	}
	return r.fixtureRunner.Output(ctx, args...)
}
func TestEntryFailureAdvice(t *testing.T) {
	timedOut := errors.New("wsl --distribution Ubuntu: exit status 0xffffffff: Wsl/Service/0x8007274C")
	for _, tc := range []struct {
		name    string
		err     error
		patient bool
		entry   bool
		code    string
	}{
		{"service timeout", timedOut, true, true, CodeEntryTimeout},
		{"service timeout in a short scan", timedOut, false, true, CodeEntryTimeout},
		{"no answer", context.DeadlineExceeded, true, true, CodeEntryTimeout},
		{"no answer in a short scan", context.DeadlineExceeded, false, true, ""},
		{"other failure", errors.New("exit status 1"), true, true, ""},
		{"standard rights unavailable", errStandardRights, true, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Scanner{Runner: &entryRunner{fixtureRunner{running: "Ubuntu Test"}, tc.err}}
			scan := s.Scan
			if tc.patient {
				scan = s.ScanPatient
			}
			state, err := scan(context.Background(), "")
			var entry *EntryError
			if !errors.Is(err, tc.err) || errors.As(err, &entry) != tc.entry {
				t.Fatalf("got %v", err)
			}
			state.Fail(err)
			if state.ErrorCode != tc.code || (state.Hint != "") != (tc.code != "") || state.Error != err.Error() {
				t.Fatalf("got %+v", state)
			}
		})
	}
}
func TestAdviceIsTentativeAndDoesNotOutliveItsError(t *testing.T) {
	var s Snapshot
	s.Fail(errEntryTimeout)
	if !strings.Contains(s.Hint, "may be") || !strings.Contains(s.Hint, "wsl --shutdown") {
		t.Fatal(s.Hint)
	}
	s.Fail(errors.New("other"))
	if s.ErrorCode != "" || s.Hint != "" {
		t.Fatalf("%+v", s)
	}
}
