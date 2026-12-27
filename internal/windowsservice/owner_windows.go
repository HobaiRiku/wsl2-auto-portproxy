package windowsservice

import (
	"errors"
	"fmt"
	"io/fs"
	"os/user"
	"strings"
)

// CheckOwner refuses an account other than the one wslpp was installed for,
// whose WSL and .wslconfig are different ones.
func CheckOwner() error {
	d, err := loadDeployment()
	if errors.Is(err, fs.ErrNotExist) {
		return nil // not installed
	}
	if err != nil {
		return fmt.Errorf("cannot check which account wslpp was installed for; run this command as that account: %w", err)
	}
	current, err := user.Current()
	if err != nil {
		return err
	}
	if !strings.EqualFold(current.Uid, d.OwnerSID) {
		return fmt.Errorf("wslpp is installed for %s, but this window runs as %s; run this command as %s", d.Account, current.Username, d.Account)
	}
	return nil
}
