package main

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"clubmate/pkg/contract"
)

const reportSubmitMethod = "report.submit"

type phoneReportRequest struct {
	RequestID  string               `json:"requestId"`
	Text       string               `json:"text"`
	Device     string               `json:"device"`
	Model      string               `json:"model"`
	AppVersion string               `json:"appVersion"`
	Mac        bool                 `json:"mac"`
	Files      []contract.PhoneFile `json:"files"`
}

type phoneReportResult struct {
	ID string `json:"id"`
}

var relayClientError = regexp.MustCompile(`report relay: (4\d\d) `)

func finalReportError(message string) bool {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusRequestEntityTooLarge} {
		if strings.Contains(message, reportRefusals[status].Error()) {
			return true
		}
	}
	if strings.Contains(message, errReportTooBig.Error()) {
		return true
	}
	m := relayClientError.FindStringSubmatch(message)
	return m != nil && m[1] != strconv.Itoa(http.StatusRequestTimeout) && m[1] != strconv.Itoa(http.StatusTooManyRequests)
}

func (s *server) submitReport(ctx context.Context, d device, p phoneReportRequest) (string, error) {
	size := 0
	for _, f := range p.Files {
		size += len(f.Data)
	}
	id, err := s.backend.SubmitReport(ctx, d, contract.PhoneReport{Text: p.Text, DeviceID: d.ID, Device: d.Name, Model: d.Model, AppVersion: p.AppVersion, Mac: p.Mac, Files: p.Files})
	if err != nil {
		api := toAPIError(err)
		logEvent("report", "device", logID(d.ID), "bytes", strconv.Itoa(size), "err", api.Code)
		if outcomeUnknown(err) || api.Code == codeInvalidParams {
			return "", err
		}
		if finalReportError(api.Message) {
			return "", &apiError{Code: codeRefused, Message: api.Message}
		}
		return "", &apiError{Code: codeFailed, Message: api.Message}
	}
	logEvent("report", "device", logID(d.ID), "bytes", strconv.Itoa(size), "id", id)
	return id, nil
}
