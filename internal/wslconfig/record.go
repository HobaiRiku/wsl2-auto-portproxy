package wslconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Phases of a Record.
const (
	PhaseChanging  = "changing"  // .wslconfig may have been changed; not finished
	PhaseRestoring = "restoring" // the same while going back
	PhaseWaiting   = "waiting"   // changed, and WSL was left running
	PhaseDone      = "done"
	PhaseRestored  = "restored"
)

// Record is what is needed to undo the last change wslpp made to .wslconfig.
// It is on disk before the file is touched, so that a switch cut short, even by
// a power failure, can be recognized and undone.
type Record struct {
	Phase   string    `json:"phase"`
	Mode    string    `json:"mode"` // the mode that was asked for
	Path    string    `json:"path"` // of the file that was changed
	Started time.Time `json:"startedAt"`

	Existed bool   `json:"existed"`          // there was a .wslconfig before
	Backup  string `json:"backup,omitempty"` // its copy
	Before  string `json:"beforeSHA256,omitempty"`
	After   string `json:"afterSHA256"`

	HadMode bool   `json:"hadMode"` // networkingMode was set before
	OldMode string `json:"oldMode,omitempty"`
	// Effective is the mode WSL was using before, empty when not known.
	Effective string `json:"effectiveMode,omitempty"`
}

// Unfinished reports a switch that did not reach its end. It may also be
// running at this moment.
func (r Record) Unfinished() bool { return r.Phase == PhaseChanging || r.Phase == PhaseRestoring }

// RecordPath is where the record of a user profile is kept.
func RecordPath(profile string) string {
	return filepath.Join(profile, ".wslpp", "network-switch.json")
}

// LoadRecord returns nil when wslpp has never changed the file.
func LoadRecord(profile string) (*Record, error) {
	data, err := os.ReadFile(RecordPath(profile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r Record
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", RecordPath(profile), err)
	}
	return &r, nil
}
