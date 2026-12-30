//go:build !darwin && !linux

package process

import (
	"errors"
	"os/exec"
	"time"
)

type processTree struct{}

func validateProcessTreeSupport() error {
	return errors.New("controlled process trees are unsupported on this operating system")
}

func configureProcessTree(*exec.Cmd) {}

func newProcessTree(int, time.Duration) (*processTree, error) {
	return nil, errors.New("controlled process trees are unsupported on this operating system")
}

func (*processTree) stopProcessesOnce() error { return nil }
func (*processTree) observationError() error  { return nil }
