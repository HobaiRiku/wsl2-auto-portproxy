package netmode

import (
	"path/filepath"

	"github.com/HobaiRiku/wsl2-auto-portproxy/internal/wslconfig"
)

// MirroredProblem says why this PC cannot use mirrored mode, or that it is not
// known. It is empty when the known requirements are met.
func (r Report) MirroredProblem() string {
	for _, rule := range []struct {
		applies bool
		text    string
	}{
		{r.Windows.Value == "", "the Windows version could not be read: " + r.Windows.Error},
		{olderBuild(r.Windows.Value), "mirrored mode needs Windows 11 22H2 (10.0.22621) or later; this is " + r.Windows.Value},
		{r.WSL.Value == "", "the WSL version could not be read (" + r.WSL.Error + "); try: wsl --update"},
		{olderVersion(r.WSL.Value, minWSLVersion), "wslpp expects WSL " + minWSLVersion + " or later for mirrored mode; this is " + r.WSL.Value + ". Run: wsl --update"},
	} {
		if rule.applies {
			return rule.text
		}
	}
	return ""
}

// UserProfile is the profile folder of the account wslpp runs as.
func UserProfile() (string, error) { return userProfile() }

// applyRecord adds what the record of the last switch by wslpp says about the
// file: whether that switch is unfinished, and whether it wrote what the file
// contains now.
func (c *Configured) applyRecord() {
	if c.Path == "" {
		return
	}
	record, err := wslconfig.LoadRecord(filepath.Dir(c.Path))
	if err != nil || record == nil {
		return
	}
	c.SwitchUnfinished = record.Unfinished()
	written := map[string]string{wslconfig.PhaseWaiting: record.After, wslconfig.PhaseRestored: record.Before}[record.Phase]
	c.changedByUs = c.hash != "" && c.hash == written
}
