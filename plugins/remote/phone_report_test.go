package main

import (
	"context"
	"strconv"

	"clubmate/pkg/contract"
)

func (b *fakeBackend) SubmitReport(_ context.Context, _ device, p contract.PhoneReport) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reports = append(b.reports, p)
	if b.reportErr != nil {
		return "", b.reportErr
	}
	return "rpt_" + strconv.Itoa(len(b.reports)), nil
}
