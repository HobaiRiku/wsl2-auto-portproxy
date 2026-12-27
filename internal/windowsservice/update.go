package windowsservice

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// The transaction is independent of SCM so failure recovery is exercised on
// every development platform; Windows supplies the actual operations.
type updateOperations struct {
	stop, start, backup, replace, restore, healthy func() error
	cleanup                                        func()
}

func updateBinary(o updateOperations) error {
	if err := o.stop(); err != nil {
		return err
	}
	if err := o.backup(); err != nil {
		return errors.Join(err, o.start())
	}
	if err := o.replace(); err != nil {
		if restoreErr := o.restore(); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore the previous version: %w", restoreErr))
		}
		return errors.Join(err, o.start())
	}
	failure := o.start()
	if failure == nil {
		failure = o.healthy()
	}
	if failure == nil {
		o.cleanup()
		return nil
	}
	if err := o.stop(); err != nil {
		return fmt.Errorf("update failed (%v); unable to stop for rollback: %w", failure, err)
	}
	if err := o.restore(); err != nil {
		return fmt.Errorf("update failed (%v); rollback binary: %w", failure, err)
	}
	if err := o.start(); err != nil {
		return fmt.Errorf("update failed (%v); rollback restart: %w", failure, err)
	}
	return fmt.Errorf("update failed; previous binary restored: %w", failure)
}

// discoveryProblem waits for the running instance to read WSL once and returns
// why it cannot. The health check only proves that the process answers.
func discoveryProblem(address string, timeout, interval time.Duration) error {
	client := &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	read := func() (done bool, err error) {
		response, err := client.Get(address + "/api/status")
		if err != nil {
			return false, err
		}
		defer response.Body.Close()
		var status struct {
			WSL struct {
				LastScan *time.Time `json:"lastScan"`
				Error    string     `json:"error"`
				Hint     string     `json:"hint"`
			} `json:"wsl"`
		}
		if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&status); err != nil {
			return false, err
		}
		if status.WSL.Hint != "" {
			return false, fmt.Errorf("%s\n%s", status.WSL.Error, status.WSL.Hint)
		}
		if status.WSL.Error != "" {
			return false, errors.New(status.WSL.Error)
		}
		return status.WSL.LastScan != nil, nil
	}
	deadline := time.Now().Add(timeout)
	for {
		done, err := read()
		if done {
			return nil
		}
		if time.Now().After(deadline) {
			if err == nil {
				err = errors.New("no scan has finished yet")
			}
			return err
		}
		time.Sleep(interval)
	}
}
