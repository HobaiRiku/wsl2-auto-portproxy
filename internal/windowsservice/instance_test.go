package windowsservice

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestBackgroundIsOnlyTheInstanceOfTheTask(t *testing.T) {
	d := Deployment{Executable: `C:\ProgramData\wslpp\bin\wslpp.exe`, Home: `C:\ProgramData\wslpp\data`}
	for _, tc := range []struct {
		name  string
		image string
		args  []string
		want  bool
	}{
		{"task", d.Executable, []string{"run", "--background", "--home", d.Home, "--listen", "127.0.0.1:47831"}, true},
		{"task of an earlier version", d.Executable, []string{"run", "--home", d.Home, "--listen", "127.0.0.1:47831"}, true},
		{"other letter case", strings.ToUpper(d.Executable), []string{"run", "--home", strings.ToLower(d.Home)}, true},
		{"this stop command", d.Executable, []string{"stop"}, false},
		{"this start command", d.Executable, []string{"start"}, false},
		{"finished elevated window", d.Executable, []string{"restart", "--pause-on-exit"}, false},
		{"foreground with its own data", d.Executable, []string{"run"}, false},
		{"foreground with other data", d.Executable, []string{"run", "--home", `C:\test`}, false},
		{"home without a value", d.Executable, []string{"run", "--home"}, false},
		{"other copy of the program", `C:\Downloads\wslpp.exe`, []string{"run", "--home", d.Home}, false},
	} {
		if got := d.background(process{image: tc.image, args: tc.args, readable: true}); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	if !d.background(process{image: d.Executable}) {
		t.Error("an unreadable process of the installed program must count, so that stop waits for it")
	}
}

// fakeTask records the calls; running is what each check returns in turn, and
// the last value repeats.
func fakeTask(calls *[]string, running []bool, fail string) taskOperations {
	step := func(name string) func() error {
		return func() error {
			*calls = append(*calls, name)
			if name == fail {
				return errors.New(name + " failed")
			}
			return nil
		}
	}
	return taskOperations{
		enable: step("enable"), disable: step("disable"), run: step("run"), end: step("end"),
		awaitExit: step("awaitExit"), awaitHealthy: step("awaitHealthy"),
		running: func() (bool, error) {
			value := running[0]
			if len(running) > 1 {
				running = running[1:]
			}
			return value, nil
		},
	}
}

func TestStartConfirmsTheBackgroundInstance(t *testing.T) {
	for _, tc := range []struct {
		name    string
		running []bool
		fail    string
		calls   []string
		err     string
	}{
		{"stopped", []bool{false, true}, "", []string{"enable", "run", "awaitHealthy"}, ""},
		{"already running", []bool{true}, "", []string{"enable", "awaitHealthy"}, ""},
		{"running without an answer", []bool{true}, "awaitHealthy", []string{"enable", "awaitHealthy"}, "awaitHealthy failed"},
		{"never answers", []bool{false}, "awaitHealthy", []string{"enable", "run", "awaitHealthy"}, "awaitHealthy failed"},
		{"another program answers", []bool{false}, "", []string{"enable", "run", "awaitHealthy"}, "not running"},
		{"run fails", []bool{false}, "run", []string{"enable", "run"}, "run failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			err := fakeTask(&calls, tc.running, tc.fail).start()
			if !reflect.DeepEqual(calls, tc.calls) {
				t.Errorf("calls %v, want %v", calls, tc.calls)
			}
			if (err != nil) != (tc.err != "") || err != nil && !strings.Contains(err.Error(), tc.err) {
				t.Errorf("err %v, want %q", err, tc.err)
			}
		})
	}
}

func TestStopWaitsForTheInstanceToExit(t *testing.T) {
	var calls []string
	if err := fakeTask(&calls, []bool{true}, "end").stop(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"disable", "end", "awaitExit"}; !reflect.DeepEqual(calls, want) {
		t.Errorf("calls %v, want %v", calls, want)
	}
}
