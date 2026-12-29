package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	devicePushTokenCommand = "remote.device-push-token"
	deviceNameCommand      = "remote.device-name"
	deviceColourCommand    = "remote.device-colour"
	deviceReportCommand    = "remote.device-report"
	deviceMacsCommand      = "remote.macs"
)

var (
	errNotADevice = errors.New("only a paired phone or iPad asks this, about itself")

	deviceCommands = map[string]func(s *server, ctx context.Context, d device, args json.RawMessage) (any, error){
		devicePushTokenCommand: deviceCommand(func(s *server, ctx context.Context, d device, p pushTokenRequest) (any, error) {
			return s.pushToken(ctx, d, p)
		}),
		deviceNameCommand: deviceCommand(func(s *server, ctx context.Context, _ device, p nameRequest) (any, error) {
			return s.setIdentityName(ctx, p.Name)
		}),
		deviceColourCommand: deviceCommand(func(s *server, ctx context.Context, _ device, p colourRequest) (any, error) {
			return s.setIdentityColour(ctx, p.Colour)
		}),
		deviceReportCommand: deviceCommand(func(s *server, ctx context.Context, d device, p phoneReportRequest) (any, error) {
			return s.deviceReport(ctx, d, p)
		}),
		deviceMacsCommand: deviceCommand(func(s *server, ctx context.Context, d device, p macsRequest) (any, error) {
			if err := s.macs(ctx, d, p.Macs); err != nil {
				return nil, err
			}
			res := deviceMacsResult{Computer: s.identity.get()}
			if s.tun != nil {
				res.Tunnel = s.tun.info()
			}
			return res, nil
		}),
	}
)

type deviceMacsResult struct {
	Computer computer    `json:"computer"`
	Tunnel   *tunnelInfo `json:"tunnel,omitempty"`
}

type deviceReportResult struct {
	ID string `json:"id,omitempty"`
	// Refused are the words of a refusal that a second try cannot change.
	Refused string `json:"refused,omitempty"`
}

func deviceCommand[P any](run func(s *server, ctx context.Context, d device, p P) (any, error)) func(*server, context.Context, device, json.RawMessage) (any, error) {
	return func(s *server, ctx context.Context, d device, args json.RawMessage) (any, error) {
		var p P
		if err := pluginsdk.DecodeArgs(args, &p); err != nil {
			return nil, err
		}
		out, err := run(s, ctx, d, p)
		if api, ok := errors.AsType[*apiError](err); ok {
			return nil, errors.New(api.Message)
		}
		return out, err
	}
}

// callingDevice is the device that signed the line of the call. No field of the call names it.
func (s *server) callingDevice(cmd pluginsdk.CommandRun) (device, error) {
	if cmd.Agent || cmd.Caller != "" || cmd.Through != "" || cmd.By.Kind != contract.KindApp || cmd.By.Local {
		return device{}, fmt.Errorf("%s: %w", cmd.ID, errNotADevice)
	}
	d, ok := s.devices.byID(cmd.By.Device)
	if !ok {
		return device{}, fmt.Errorf("%s: %w", cmd.ID, errUnknownDevice)
	}
	return d, nil
}

func (s *server) deviceReport(ctx context.Context, d device, p phoneReportRequest) (deviceReportResult, error) {
	id, err := s.submitReport(ctx, d, p)
	if api, ok := errors.AsType[*apiError](err); ok && api.Code == codeRefused {
		return deviceReportResult{Refused: api.Message}, nil
	}
	return deviceReportResult{ID: id}, err
}
