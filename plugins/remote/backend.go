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
	Grant(ctx context.Context, device, line string) (string, error)
	PinDevice(ctx context.Context, device string, key []byte) ([]byte, error)
	ForgetDevice(ctx context.Context, device string) error
	SubmitReport(ctx context.Context, p contract.PhoneReport) (string, error)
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

func (b hostBackend) Grant(ctx context.Context, device, line string) (string, error) {
	var out contract.GrantResult
	err := b.host.Call(ctx, contract.MethodGrant, contract.GrantParams{Device: device, Line: line}, &out)
	return out.Ticket, err
}

func (b hostBackend) PinDevice(ctx context.Context, device string, key []byte) ([]byte, error) {
	var out contract.DeviceKey
	err := b.host.Call(ctx, contract.MethodDevicePin, contract.DeviceKey{Device: device, PublicKey: key}, &out)
	return out.PublicKey, err
}

func (b hostBackend) ForgetDevice(ctx context.Context, device string) error {
	return b.host.Call(ctx, contract.MethodDeviceDrop, contract.DeviceParams{Device: device}, nil)
}

func (b hostBackend) SubmitReport(ctx context.Context, p contract.PhoneReport) (string, error) {
	var out phoneReportResult
	err := b.host.Call(ctx, reportSubmitMethod, p, &out)
	return out.ID, err
}
