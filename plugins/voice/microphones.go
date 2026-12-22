package main

import (
	"context"
	"errors"
	"slices"

	"clubmate/pkg/sdui"
)

const microphonesKey = "microphones"

var errMicrophonesUserOnly = errors.New("only the user's Mac client reports the microphones")

type microphone struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Headset bool   `json:"headset,omitempty"`
	Default bool   `json:"default,omitempty"`
}

type microphonesArgs struct {
	Devices []microphone `json:"devices"`
}

func (v *voice) loadMicrophones(ctx context.Context) []microphone {
	var list []microphone
	_, err := v.h.StorageGet(ctx, microphonesKey, &list)
	logError("load the microphones", err)
	return list
}

func (v *voice) setMicrophones(ctx context.Context, args microphonesArgs, agent bool) error {
	if agent {
		return errMicrophonesUserOnly
	}
	v.settingsMu.Lock()
	defer v.settingsMu.Unlock()
	if slices.Equal(v.loadMicrophones(ctx), args.Devices) {
		return nil
	}
	if err := v.h.StorageSet(ctx, microphonesKey, args.Devices); err != nil {
		return err
	}
	s, key, err := v.loadSettings(ctx)
	if err != nil {
		return err
	}
	v.conversationSettingsChanged(s)
	return v.renderSettings(ctx, s, key)
}

func pickedMicrophone(list []microphone, id string) (microphone, bool) {
	i := slices.IndexFunc(list, func(m microphone) bool { return id != "" && m.ID == id || id == "" && m.Default })
	if i < 0 {
		return microphone{}, false
	}
	return list[i], true
}

func microphoneInput(list []microphone, id string) string {
	if m, ok := pickedMicrophone(list, id); ok && m.Headset {
		return inputHeadphones
	}
	return inputMac
}

func microphoneRow(list []microphone, s settings) sdui.Node {
	control := sdui.WithAction(sdui.Select("microphone", microphoneOptions(list, s), s.Microphone), "microphone")
	m, ok := pickedMicrophone(list, s.Microphone)
	switch {
	case s.Microphone != "" && !ok:
		return sdui.SettingRowUnder("Microphone", control, sdui.WithTone(sdui.Text("Not connected."), "warning"), sdui.MutedText("Using the system default."))
	case m.Headset:
		return sdui.SettingRow("Microphone", "Bluetooth headphones sound worse while their microphone is open.", control)
	}
	return sdui.SettingRow("Microphone", "", control)
}

func microphoneOptions(list []microphone, s settings) []sdui.Option {
	system := "System default"
	if m, ok := pickedMicrophone(list, ""); ok {
		system += " · " + m.Name
	}
	options := []sdui.Option{{Value: "", Label: system}}
	for _, m := range list {
		options = append(options, sdui.Option{Value: m.ID, Label: m.Name})
	}
	if _, ok := pickedMicrophone(list, s.Microphone); s.Microphone != "" && !ok {
		options = append(options, sdui.Option{Value: s.Microphone, Label: s.MicrophoneName})
	}
	return options
}
