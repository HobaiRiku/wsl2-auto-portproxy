package windowsservice

import (
	"fmt"
	"os"
	"time"
)

// A stopped process can hold its image briefly after SCM reports it stopped.
const removeAttempts = 10

var removeRetryDelay = 200 * time.Millisecond

// removeInstalled deletes what install leaves outside SCM and Task Scheduler.
// It also runs when the registration is already gone, so the firewall rule must
// be removed here and not only after a successful unregistration. It is
// independent of Windows so that it is exercised on every development platform.
// The record goes last: without it a repeated uninstall has nothing to clean.
func removeInstalled(d Deployment, record string, removeRule func(program string)) error {
	removeRule(d.Executable)
	err := removeIfExists(d.Executable)
	for attempt := 1; err != nil && attempt < removeAttempts; attempt++ {
		time.Sleep(removeRetryDelay)
		err = removeIfExists(d.Executable)
	}
	if err != nil {
		return fmt.Errorf("program file not removed; close whatever is using it, then run uninstall again from a wslpp.exe outside its directory: %w", err)
	}
	return removeIfExists(record)
}
func removeIfExists(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
