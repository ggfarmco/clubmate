package main

import (
	"context"
	"encoding/json"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const busPageSize = 1000

type backend interface {
	Commands(ctx context.Context) ([]commandInfo, error)
	Run(ctx context.Context, id, workspace string, args json.RawMessage) (json.RawMessage, error)
	Workspaces(ctx context.Context) ([]pluginsdk.Workspace, error)
	Events(ctx context.Context, after int64) ([]pluginsdk.Event, error)
	Head(ctx context.Context) (int64, error)
	Version(ctx context.Context) (string, error)
	Plugins(ctx context.Context) ([]contract.PluginState, error)
	Grant(ctx context.Context, d device, key []byte, line string) (string, error)
	PinDevice(ctx context.Context, p contract.DevicePinParams) (contract.DevicePinResult, error)
	SubmitReport(ctx context.Context, d device, p contract.PhoneReport) (string, error)
}

type kvStore interface {
	StorageGet(ctx context.Context, key string, out any) (bool, error)
	StorageSet(ctx context.Context, key string, v any) error
	StorageDelete(ctx context.Context, key string) error
	StorageList(ctx context.Context, prefix string) ([]string, error)
}

type commandInfo struct {
	ID      string   `json:"id"`
	Aliases []string `json:"aliases"`
	Remote  bool     `json:"remote"`
	Running bool     `json:"running"`
}

type hostBackend struct {
	host *pluginsdk.Host
	// paired takes the pairings that the core returns with a verified computer.
	paired func(machine string, list []contract.DeviceBinding)
}

// The core's private requests carry these fields next to the ones of the contract.
type grantRequest struct {
	contract.GrantParams
	PublicKey []byte `json:"publicKey"`
}

type reportRequest struct {
	contract.PhoneReport
	Admission *contract.LineAdmission `json:"admission"`
}

type seqResult struct {
	Seq int64 `json:"seq"`
}

type pingResult struct {
	Version string `json:"version"`
}

func (b hostBackend) Commands(ctx context.Context) ([]commandInfo, error) {
	var out []commandInfo
	err := b.host.Call(ctx, "command.list", struct{}{}, &out)
	return out, err
}

func (b hostBackend) Run(ctx context.Context, id, workspace string, args json.RawMessage) (json.RawMessage, error) {
	var out json.RawMessage
	err := b.host.RunCommand(ctx, id, workspace, args, &out)
	return out, err
}

func (b hostBackend) Workspaces(ctx context.Context) ([]pluginsdk.Workspace, error) {
	return b.host.ListWorkspaces(ctx)
}

func (b hostBackend) Events(ctx context.Context, after int64) ([]pluginsdk.Event, error) {
	var out []pluginsdk.Event
	err := b.host.Call(ctx, "bus.read", contract.ReadBusParams{Pattern: busPattern, After: after, Limit: busPageSize}, &out)
	return out, err
}

func (b hostBackend) Head(ctx context.Context) (int64, error) {
	var out seqResult
	err := b.host.Call(ctx, "bus.head", struct{}{}, &out)
	return out.Seq, err
}

func (b hostBackend) Version(ctx context.Context) (string, error) {
	var out pingResult
	err := b.host.Call(ctx, "core.ping", struct{}{}, &out)
	return out.Version, err
}

// Plugins reads the state of every plugin. It changes nothing in the core.
func (b hostBackend) Plugins(ctx context.Context) ([]contract.PluginState, error) {
	var list []struct {
		contract.PluginState
		Manifest struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"manifest"`
	}
	if err := b.host.Call(ctx, "plugin.list", struct{}{}, &list); err != nil {
		return nil, err
	}
	out := make([]contract.PluginState, 0, len(list))
	for _, p := range list {
		p.PluginState.Name, p.PluginState.Version = p.Manifest.Name, p.Manifest.Version
		out = append(out, p.PluginState)
	}
	return out, nil
}

func (b hostBackend) Grant(ctx context.Context, d device, key []byte, line string) (string, error) {
	var out contract.GrantResult
	err := b.host.Call(ctx, contract.MethodGrant, grantRequest{contract.GrantParams{Device: d.ID, Line: line, Admission: d.Admission}, key}, &out)
	return out.Ticket, err
}

func (b hostBackend) PinDevice(ctx context.Context, p contract.DevicePinParams) (contract.DevicePinResult, error) {
	var out contract.DevicePinResult
	err := b.host.Call(ctx, contract.MethodDevicePin, p, &out)
	return out, err
}

func (b hostBackend) SubmitReport(ctx context.Context, d device, p contract.PhoneReport) (string, error) {
	var out phoneReportResult
	err := b.host.Call(ctx, reportSubmitMethod, reportRequest{p, d.Admission}, &out)
	return out.ID, err
}
