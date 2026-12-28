package windowsservice

import (
	"errors"
	"slices"
	"strings"
)

// process is one running process, with the arguments after the program name.
type process struct {
	image    string
	args     []string
	readable bool // false when Windows does not give the arguments
}

// background reports whether p is the instance that the task of d starts. The
// installed program also runs commands such as stop, and their elevated windows
// stay open until Enter is pressed, so its path alone does not tell. A process
// that cannot be read counts, so that stop does not finish too early.
func (d Deployment) background(p process) bool {
	if !strings.EqualFold(p.image, d.Executable) {
		return false
	}
	if !p.readable {
		return true
	}
	home := slices.Index(p.args, "--home") + 1
	return len(p.args) > 0 && p.args[0] == "run" && home > 0 && home < len(p.args) && strings.EqualFold(p.args[home], d.Home)
}

// taskOperations are the steps with effects outside this process.
type taskOperations struct {
	enable, disable, run, end func() error
	running                   func() (bool, error)
	awaitExit, awaitHealthy   func() error
}

// start succeeds only when the background instance runs and answers. Another
// wslpp on the same address would answer too, so both are checked.
func (o taskOperations) start() error {
	if err := o.enable(); err != nil {
		return err
	}
	ok, err := o.running()
	if err != nil {
		return err
	}
	if !ok {
		if err := o.run(); err != nil {
			return err
		}
	}
	if err := o.awaitHealthy(); err != nil {
		return err
	}
	if ok, err = o.running(); err != nil {
		return err
	}
	if !ok {
		return errors.New("the background wslpp is not running; another wslpp answers on its address, so stop that one first")
	}
	return nil
}

func (o taskOperations) stop() error {
	if err := o.disable(); err != nil {
		return err
	}
	o.end() // fails harmlessly when not running
	return o.awaitExit()
}
