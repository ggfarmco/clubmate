package rpc

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"clubmate/internal/diagnostics"
	"clubmate/internal/notify"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/report"
)

const (
	reportSubmitMethod = "report.submit"

	reportSource       = "phone"
	phoneMaxFiles      = 20
	phoneMaxAppVersion = 128
)

var (
	errReportSubmitCaller = deniedError("report.submit is only for the remote plugin")
	errReportMacLogs      = deniedError("Only the owner sends the logs of this computer. Turn them off and send again.")
	errReportInFlight     = invalidParams("a report from this phone is still being sent")
	phoneFileName         = regexp.MustCompile(`^phone/[a-z0-9_-][a-z0-9._-]{0,63}$`)
)

type reportSubmitResult struct {
	ID string `json:"id"`
}

type phoneSubmission struct {
	contract.PhoneReport
	Admission *contract.LineAdmission `json:"admission"`
}

func (s *Server) reportSubmit(ctx context.Context, in phoneSubmission) (reportSubmitResult, error) {
	p := in.PhoneReport
	var check, person string
	allowed := func() bool {
		s.remote.Lock()
		defer s.remote.Unlock()
		if s.onlyRemote(ctx, "submits reports", true) != nil {
			return false
		}
		if check != "" && s.remote.ready.Check != check {
			return false
		}
		check = s.remote.ready.Check
		g, err := s.active(ctx, grant{pipe: s.remote.pipe, GrantParams: contract.GrantParams{Device: p.DeviceID, Person: person, Admission: in.Admission}})
		person = g.Person
		return err == nil
	}
	if !allowed() {
		return reportSubmitResult{}, errReportSubmitCaller
	}
	if err := checkPhoneReport(p); err != nil {
		return reportSubmitResult{}, err
	}
	if p.Mac && person != s.people.Owner() {
		return reportSubmitResult{}, errReportMacLogs
	}
	if s.dirs == nil {
		return reportSubmitResult{}, errNoDiagnostics
	}
	release, err := s.holdPhoneReport(p)
	if err != nil {
		return reportSubmitResult{}, err
	}
	defer release()
	now := time.Now()
	var entries []diagnostics.Entry
	if p.Mac {
		mac, err := s.macLogEntries("", now)
		if err != nil {
			return reportSubmitResult{}, err
		}
		entries = mac
	}
	for _, f := range p.Files {
		entries = append(entries, diagnostics.Entry{Name: f.Name, Data: f.Data})
	}
	if err := os.MkdirAll(s.dirs.DiagnosticsDir(), 0o700); err != nil {
		return reportSubmitResult{}, err
	}
	if err := errors.Join(s.maskEntries(ctx, entries), s.maskTexts(ctx, &p.Text)); err != nil {
		return reportSubmitResult{}, err
	}
	entries, err = withMeta(entries, report.Meta{Text: p.Text, AppVersion: p.AppVersion, Source: reportSource, Device: p.Device, Model: p.Model}, now)
	if err != nil {
		return reportSubmitResult{}, err
	}
	zipPath := filepath.Join(s.dirs.DiagnosticsDir(), reportDirPrefix+now.Format(reportTimeLayout)+"-"+rand.Text()+".zip")
	if !allowed() {
		return reportSubmitResult{}, errReportSubmitCaller
	}
	reportID, err := s.uploadReport(ctx, zipPath, now, entries)
	if err != nil {
		return reportSubmitResult{}, err
	}
	s.notifyPhoneReport(ctx, p)
	return reportSubmitResult{ID: reportID}, nil
}

func (s *Server) holdPhoneReport(p contract.PhoneReport) (func(), error) {
	key := cmp.Or(p.DeviceID, p.Device)
	s.phoneReportsMu.Lock()
	defer s.phoneReportsMu.Unlock()
	if s.phoneReports[key] {
		return nil, errReportInFlight
	}
	if s.phoneReports == nil {
		s.phoneReports = map[string]bool{}
	}
	s.phoneReports[key] = true
	return func() {
		s.phoneReportsMu.Lock()
		defer s.phoneReportsMu.Unlock()
		delete(s.phoneReports, key)
	}, nil
}

func (s *Server) notifyPhoneReport(ctx context.Context, p contract.PhoneReport) {
	if s.bus == nil {
		return
	}
	home, err := s.svc.HomeWorkspace(ctx)
	if err != nil {
		s.logger.Error("phone report notification: home workspace", "err", err)
		return
	}
	device := cmp.Or(strings.TrimSpace(p.Device), "A phone")
	message := device + " sent a problem report"
	if p.Mac {
		message += " with this Mac's logs"
	}
	raw, err := json.Marshal(notifyPayload{
		ID:        id.New(notifyPrefix),
		Workspace: home.ID,
		Message:   notify.Clip(message, notify.MaxMessage),
		Kind:      notify.DefaultKind,
		Quiet:     true,
		TS:        time.Now().UTC().Format(notifyTimeLayout),
	})
	if err != nil {
		s.logger.Error("phone report notification: marshal", "err", err)
		return
	}
	if _, err := s.bus.Publish(ctx, notify.Topic, CallerFrom(ctx).String(), raw); err != nil {
		s.logger.Error("phone report notification: publish", "err", err)
	}
}

func checkPhoneReport(p contract.PhoneReport) error {
	if err := checkReportText(p.Text, ""); err != nil {
		return err
	}
	if strings.TrimSpace(p.Text) == "" {
		return invalidParams("text is required")
	}
	if len(p.AppVersion) > phoneMaxAppVersion {
		return invalidParams(fmt.Sprintf("appVersion: at most %d characters", phoneMaxAppVersion))
	}
	if len(p.Files) > phoneMaxFiles {
		return invalidParams(fmt.Sprintf("files: at most %d files", phoneMaxFiles))
	}
	seen := map[string]bool{}
	var total int64
	for _, f := range p.Files {
		if !phoneFileName.MatchString(f.Name) {
			return invalidParams(fmt.Sprintf("files: %q must be phone/ and a name of up to 64 a-z, 0-9, '.', '_' or '-' that doesn't start with '.'", f.Name))
		}
		if seen[f.Name] {
			return invalidParams(fmt.Sprintf("files: %q is listed twice", f.Name))
		}
		seen[f.Name] = true
		total += int64(len(f.Data))
	}
	if total > report.MaxBundle {
		return invalidParams(fmt.Sprintf("files: over %d MiB", report.MaxBundle>>20))
	}
	return nil
}
