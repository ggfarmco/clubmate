package main

import (
	"context"
	"encoding/json"
)

const (
	editorStateMethod  = "editor.state"
	pluginChangedTopic = "plugin.changed"
	reviewDiffview     = "diffview"
	reviewHidden       = "hidden"
)

type editorState struct {
	Review string `json:"review"`
}

func (a *app) loadEditorReview(ctx context.Context) bool {
	var st editorState
	if err := a.host.Call(ctx, editorStateMethod, struct{}{}, &st); err != nil {
		logError("editor state", err)
		return false
	}
	old := a.editorReview.Swap(&st.Review)
	return old == nil || *old != st.Review
}

func (a *app) editorReviewMode() string {
	if p := a.editorReview.Load(); p != nil {
		return *p
	}
	return reviewDiffview
}

func (a *app) pluginChanged(payload json.RawMessage) {
	var p struct {
		ID      string `json:"id"`
		Running bool   `json:"running"`
		Enabled bool   `json:"enabled"`
	}
	if json.Unmarshal(payload, &p) != nil {
		return
	}
	if !p.Running {
		go a.dropHomeNeeds(context.Background(), p.ID, !p.Enabled)
		go a.dropHomeNews(context.Background(), p.ID)
	}
	if p.ID == remotePlugin {
		go a.firstSteps.loadCompanion(context.Background())
		return
	}
	if p.ID != editorPlugin {
		return
	}
	go func() {
		ctx := context.Background()
		if a.loadEditorReview(ctx) {
			a.renderAll(ctx)
		}
	}()
}
