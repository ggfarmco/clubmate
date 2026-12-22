package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"clubmate/internal/diagnostics"
	"clubmate/pkg/cmdid"
)

const (
	reportMaskSeconds = 60
	reportHoldsValue  = "holds the stored value of %s, and it is no text file, so the value cannot be masked"
	reportLeftOut     = "left out: it holds a stored value and is no text file\n"
)

var errReportMask = errors.New("the stored secrets could not be masked in the report: try again, or turn the Secrets plugin off to send it as it is")

type maskedText struct {
	Text string `json:"text"`
}

type maskedFile struct {
	Bytes   int64    `json:"bytes"`
	Names   []string `json:"names"`
	Skipped bool     `json:"skipped"`
}

func (s *Server) maskTexts(ctx context.Context, texts ...*string) error {
	for _, text := range texts {
		if *text == "" {
			continue
		}
		var out maskedText
		if on, err := s.mask(ctx, cmdid.SecretsMaskText, map[string]string{"text": *text}, &out); err != nil || !on {
			return err
		}
		*text = out.Text
	}
	return nil
}

func (s *Server) maskFiles(ctx context.Context, b *reportBundle) error {
	for i := range b.files {
		f := &b.files[i]
		var out maskedFile
		if on, err := s.mask(ctx, cmdid.SecretsMaskFile, map[string]string{"path": b.sources[f.Name]}, &out); err != nil || !on {
			return err
		}
		f.Bytes = out.Bytes
		if out.Skipped && len(out.Names) > 0 {
			f.Checked, f.Warning = false, fmt.Sprintf(reportHoldsValue, out.Names[0])
		}
	}
	return nil
}

func (s *Server) maskEntries(ctx context.Context, entries []diagnostics.Entry) error {
	if len(entries) == 0 {
		return nil
	}
	dir, err := os.MkdirTemp(s.dirs.DiagnosticsDir(), reportDirPrefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for i := range entries {
		path := filepath.Join(dir, strconv.Itoa(i))
		if err := os.WriteFile(path, entries[i].Data, 0o600); err != nil {
			return err
		}
		var out maskedFile
		on, err := s.mask(ctx, cmdid.SecretsMaskFile, map[string]string{"path": path}, &out)
		switch {
		case err != nil || !on:
			return err
		case len(out.Names) == 0:
		case out.Skipped:
			entries[i].Data = []byte(reportLeftOut)
		default:
			if entries[i].Data, err = os.ReadFile(path); err != nil {
				return err
			}
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) maskExtras(ctx context.Context, extra map[string][]byte) error {
	names := slices.Collect(maps.Keys(extra))
	entries := make([]diagnostics.Entry, 0, len(names))
	for _, name := range names {
		entries = append(entries, diagnostics.Entry{Name: name, Data: extra[name]})
	}
	if err := s.maskEntries(ctx, entries); err != nil {
		return err
	}
	for i, name := range names {
		extra[name] = entries[i].Data
	}
	return nil
}

func (s *Server) mask(ctx context.Context, id string, args, out any) (bool, error) {
	raw, err := s.runPluginCommandWithin(ctx, id, "", args, reportMaskSeconds)
	switch {
	case err == nil:
	case errors.Is(err, errUnknownCommand), errors.Is(err, ErrPluginDisabled):
		return false, nil
	default:
		s.logger.Error("mask a report", "command", id, "err", err)
		return false, errReportMask
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return false, errReportMask
	}
	return true, nil
}
