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
	UISections(ctx context.Context) ([]json.RawMessage, error)
	UIGet(ctx context.Context, workspace, viewer string, slots ...string) ([]pluginsdk.SlotView, error)
	UIEvent(ctx context.Context, ev pluginsdk.UIEvent) (json.RawMessage, error)
	UISubscribe(ctx context.Context, p pluginsdk.UISubscribe) (string, error)
	UIUnsubscribe(ctx context.Context, sub string) error
	ForgetViewer(ctx context.Context, viewer string, pairing int64) error
	PairViewer(ctx context.Context, viewer string, pairing int64) error
	UIScreens(ctx context.Context) ([]json.RawMessage, error)
	UIOpen(ctx context.Context, p pluginsdk.UIOpen) (string, error)
	UIClose(ctx context.Context, sub string) error
	UIFrameAck(ctx context.Context, sub string, rev int64) error
	UIAct(ctx context.Context, p uiActCall) (json.RawMessage, error)
	UIWindow(ctx context.Context, p uiWindowCall) (json.RawMessage, error)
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

func (b hostBackend) UISections(ctx context.Context) ([]json.RawMessage, error) {
	return b.host.UISections(ctx)
}

func (b hostBackend) UIGet(ctx context.Context, workspace, viewer string, slots ...string) ([]pluginsdk.SlotView, error) {
	return b.host.UIGet(ctx, workspace, viewer, slots...)
}

func (b hostBackend) UIEvent(ctx context.Context, ev pluginsdk.UIEvent) (json.RawMessage, error) {
	return b.host.UIEvent(ctx, ev)
}

func (b hostBackend) UISubscribe(ctx context.Context, p pluginsdk.UISubscribe) (string, error) {
	return b.host.UISubscribe(ctx, p)
}

func (b hostBackend) UIUnsubscribe(ctx context.Context, sub string) error {
	return b.host.UIUnsubscribe(ctx, sub)
}

func (b hostBackend) ForgetViewer(ctx context.Context, viewer string, pairing int64) error {
	return b.host.Call(ctx, "ui.viewer.forget", contract.ViewerPairParams{Viewer: viewer, Pairing: pairing}, nil)
}

func (b hostBackend) PairViewer(ctx context.Context, viewer string, pairing int64) error {
	return b.host.Call(ctx, "ui.viewer.pair", contract.ViewerPairParams{Viewer: viewer, Pairing: pairing}, nil)
}

func (b hostBackend) UIScreens(ctx context.Context) ([]json.RawMessage, error) {
	var out []json.RawMessage
	err := b.host.Call(ctx, "ui.screens", struct{}{}, &out)
	return out, err
}

func (b hostBackend) UIOpen(ctx context.Context, p pluginsdk.UIOpen) (string, error) {
	return b.host.UIOpen(ctx, p)
}

func (b hostBackend) UIClose(ctx context.Context, sub string) error {
	return b.host.UIClose(ctx, sub)
}

func (b hostBackend) UIFrameAck(ctx context.Context, sub string, rev int64) error {
	return b.host.UIFrameAck(ctx, sub, rev)
}

func (b hostBackend) UIAct(ctx context.Context, p uiActCall) (json.RawMessage, error) {
	var out json.RawMessage
	err := b.host.Call(ctx, "ui.act", p, &out)
	return out, err
}

func (b hostBackend) UIWindow(ctx context.Context, p uiWindowCall) (json.RawMessage, error) {
	var out json.RawMessage
	err := b.host.Call(ctx, "ui.window", p, &out)
	return out, err
}

func (b hostBackend) SubmitReport(ctx context.Context, p contract.PhoneReport) (string, error) {
	var out phoneReportResult
	err := b.host.Call(ctx, reportSubmitMethod, p, &out)
	return out.ID, err
}
