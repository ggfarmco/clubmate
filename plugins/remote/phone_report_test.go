package main

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
)

func phoneReportParams(requestID string) map[string]any {
	return map[string]any{"requestId": requestID, "text": "can't connect", "device": "Someone else", "model": "Fake", "appVersion": "0.0.71", "mac": true, "files": []map[string]any{{"name": "phone/events.log", "data": []byte("12:00 offline")}}}
}

func (b *fakeBackend) SubmitReport(_ context.Context, p contract.PhoneReport) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reports = append(b.reports, p)
	if b.reportErr != nil {
		return "", b.reportErr
	}
	return "rpt_" + strconv.Itoa(len(b.reports)), nil
}

func (b *fakeBackend) submitted() []contract.PhoneReport {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]contract.PhoneReport(nil), b.reports...)
}

func TestReportIsDedupedByRequestID(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")

	_, first := f.call(t, token, "report", phoneReportParams("r1"))
	_, second := f.call(t, token, "report", phoneReportParams("r1"))

	require.Nil(t, first.Error)
	assert.JSONEq(t, `{"id":"rpt_1"}`, string(first.Result))
	assert.JSONEq(t, string(first.Result), string(second.Result))
	assert.Len(t, f.backend.submitted(), 1)
}

func TestReportRefusedByTheRelayIsRememberedAsRefused(t *testing.T) {
	f := newFixture(t)
	token := f.pair(t, "phone")
	f.backend.reportErr = errors.New("report relay: 400 bad zip")

	_, first := f.call(t, token, "report", phoneReportParams("r1"))
	_, second := f.call(t, token, "report", phoneReportParams("r1"))

	require.NotNil(t, first.Error)
	assert.Equal(t, codeRefused, first.Error.Code)
	assert.Equal(t, first.Error, second.Error)
	assert.Len(t, f.backend.submitted(), 1)
}
