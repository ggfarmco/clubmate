package main

import (
	"context"
	"encoding/json"
	"testing"

	"clubmate/pkg/cmdid"
)

type triggersBackend struct {
	*fakeBackend
	list []pushTrigger
}

func (b *triggersBackend) Run(_ context.Context, id, workspace string, args json.RawMessage) (json.RawMessage, error) {
	var in pushTrigger
	_ = json.Unmarshal(args, &in)
	switch id {
	case cmdid.TriggersList:
		return json.Marshal(map[string]any{"triggers": b.list})
	case cmdid.TriggersAdd:
		b.list = append(b.list, pushTrigger{ID: "tr_new", Name: in.Name, Enabled: true, CreatedBy: pushTriggerOwner})
		return json.RawMessage(`{"id":"tr_new"}`), nil
	default:
		for i := range b.list {
			if b.list[i].ID == in.ID {
				b.list[i].Enabled = id == cmdid.TriggersResume
			}
		}
		return json.RawMessage(`{}`), nil
	}
}

func TestPushRuleRecreatesDeletedTrigger(t *testing.T) {
	b := &triggersBackend{fakeBackend: &fakeBackend{}, list: []pushTrigger{{ID: "tr_other", Name: "Mine", Enabled: true}}}
	a := &app{srv: &server{backend: b}, store: &memKV{data: map[string][]byte{}}}
	_ = a.store.StorageSet(t.Context(), pushTriggerKey+"prj_1", "tr_gone")
	on, off := true, false
	for _, step := range []struct {
		args pushRuleArgs
		want pushRuleReply
	}{
		{pushRuleArgs{}, pushRuleReply{Missing: true}},
		{pushRuleArgs{On: &off}, pushRuleReply{Missing: true}},
		{pushRuleArgs{On: &on}, pushRuleReply{On: true}},
		{pushRuleArgs{On: &on}, pushRuleReply{On: true}},
		{pushRuleArgs{On: &off}, pushRuleReply{}},
		{pushRuleArgs{}, pushRuleReply{}},
	} {
		got, err := a.pushRule(t.Context(), "prj_1", step.args)
		if err != nil || got != step.want {
			t.Fatalf("push rule %+v = %+v, %v, want %+v", step.args, got, err, step.want)
		}
	}
	if len(b.list) != 2 || !b.list[0].Enabled {
		t.Fatalf("triggers = %+v, want the user's own one untouched and one Push to phone", b.list)
	}
}
