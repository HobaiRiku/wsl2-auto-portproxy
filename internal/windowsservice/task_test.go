package windowsservice

import (
	"encoding/xml"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestTaskXMLIsWellFormedAndEscaped(t *testing.T) {
	d := Deployment{Home: `C:\Program Data\wslpp & co\data`, Listen: "127.0.0.1:47831", OwnerSID: "S-1-5-21-1-2-3-1001", Executable: `C:\Program Data\wslpp & co\bin\wslpp.exe`}
	var task struct {
		Principal struct {
			UserID    string `xml:"UserId"`
			LogonType string `xml:"LogonType"`
			RunLevel  string `xml:"RunLevel"`
		} `xml:"Principals>Principal"`
		Logon []string `xml:"Triggers>LogonTrigger>UserId"`
		Boot  []string `xml:"Triggers>BootTrigger>Enabled"`
		Exec  struct {
			Command   string `xml:"Command"`
			Arguments string `xml:"Arguments"`
		} `xml:"Actions>Exec"`
	}
	// encoding/xml rejects the UTF-16 declaration; the body is what matters.
	body := strings.Replace(taskXML(d), `encoding="UTF-16"`, `encoding="UTF-8"`, 1)
	if err := xml.Unmarshal([]byte(body), &task); err != nil {
		t.Fatal(err)
	}
	if task.Principal.UserID != d.OwnerSID || task.Principal.LogonType != "InteractiveToken" || task.Principal.RunLevel != "LeastPrivilege" {
		t.Fatalf("principal %+v", task.Principal)
	}
	if !reflect.DeepEqual(task.Logon, []string{d.OwnerSID}) || task.Boot != nil {
		t.Fatalf("logon triggers %q, boot triggers %q", task.Logon, task.Boot)
	}
	if task.Exec.Command != d.Executable {
		t.Fatalf("command %q", task.Exec.Command)
	}
	want := "run --background --home " + escapeArg(d.Home) + " --listen 127.0.0.1:47831"
	if task.Exec.Arguments != want {
		t.Fatalf("arguments %q, want %q", task.Exec.Arguments, want)
	}
}

func TestTaskUpdateKeepsProgramAndDefinitionTogether(t *testing.T) {
	d := Deployment{OwnerSID: "S-1-5-21-1-2-3-1001"}
	nextTask := utf16File(taskXML(d))
	oldTask := utf16File("<LogonType>S4U</LogonType>")
	program, definition := "old", string(oldTask)
	fail := true
	u := taskUpdate{next: []byte("new"), old: []byte("old"), nextTask: nextTask, oldTask: oldTask,
		write: func(p []byte) error { program = string(p); return nil },
		register: func(d []byte) error {
			if fail {
				fail = false
				return errors.New("denied")
			}
			definition = string(d)
			return nil
		}}
	ok := func() error { return nil }
	operations := updateOperations{stop: ok, start: ok, backup: ok, healthy: ok, replace: u.replace, restore: u.restore, cleanup: func() {}}
	if err := updateBinary(operations); err == nil || program != "old" || definition != string(oldTask) {
		t.Fatalf("after a failed registration: %v, program %s", err, program)
	}
	if err := updateBinary(operations); err != nil || program != "new" || definition != string(nextTask) {
		t.Fatalf("after an update: %v, program %s", err, program)
	}
	operations.healthy = func() error { return errors.New("unhealthy") }
	if err := updateBinary(operations); err == nil || program != "old" || definition != string(oldTask) {
		t.Fatalf("after a rollback: %v, program %s", err, program)
	}
}
func TestSameProgramStillReplacesAnEarlierDefinition(t *testing.T) {
	same := []byte("program")
	for definition, want := range map[string]bool{taskXML(Deployment{}): true, "<LogonType>S4U</LogonType>": false} {
		if got := (taskUpdate{next: same, old: same, oldTask: utf16File(definition)}).current(); got != want {
			t.Errorf("current %v, want %v", got, want)
		}
	}
}
