package windowsservice

import (
	"errors"
	"os"
)

// removeInstalled deletes what install leaves outside SCM and Task Scheduler.
// It also runs when the registration is already gone, so the firewall rule must
// be removed here and not only after a successful unregistration. It is
// independent of Windows so that it is exercised on every development platform.
func removeInstalled(d Deployment, record string, removeRule func(program string)) error {
	removeRule(d.Executable)
	return errors.Join(removeIfExists(d.Executable), removeIfExists(record))
}
func removeIfExists(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
