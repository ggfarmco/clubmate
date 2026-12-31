package proc

import (
	"clubmate/pkg/contract"
)

type Process = contract.ProcessInfo

var snapshotSampler = NewSampler()

func Snapshot() ([]Process, error) {
	procs, err := List()
	if err != nil {
		return nil, err
	}
	return snapshotSampler.Sample(procs), nil
}
