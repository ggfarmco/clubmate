package main

import (
	"context"
	"encoding/json"
	"errors"
	"hash/crc32"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/docext"
	"clubmate/pkg/docrender"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

// routeAsked shows the document of one question to the person whom it asks, and no other document.
const (
	routeAsked = "docs.asked"

	askedClosed = "The document is no longer available."
)

// askedScreen asks Agents for the path each time it draws, so a question that ended closes the document. The page of an ended question
// is drawn, not refused: a client keeps the last page when a draw fails.
func (d *docs) askedScreen(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	ref := agentsapi.QuestionRef{Question: r.Params["question"], Person: r.Person}
	if ref.Question == "" || ref.Person == "" {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	var doc agentsapi.QuestionDoc
	err := d.h.RunCommand(ctx, cmdid.AgentsQuestionDoc, r.WorkspaceID, ref, &doc)
	if gone(err) {
		return askedView{}.screen(), nil
	}
	if err != nil {
		return sdui.Screen{}, err
	}
	abs, src, err := load(doc.Path, func(path string) bool { return path == doc.Path })
	switch {
	case errors.Is(err, errNotFound), errors.Is(err, errNotInWorkspace):
		return askedView{}.screen(), nil
	case err != nil:
		return sdui.Screen{}, err
	}
	if err := d.shows(ctx, r, abs, src); err != nil {
		return sdui.Screen{}, err
	}
	v := askedView{asker: doc.Asker, access: doc.Access, kind: sdui.DocumentArtifact}
	if docext.IsArtifact(abs) {
		v.doc = docrender.Artifact(src, abs)
	} else {
		v.kind, v.doc = sdui.DocumentMarkdown, docrender.Render(src, docrender.Options{Path: abs, Closed: true})
	}
	v.doc.Title = titleOf(v.doc, abs, d.fileName(r.WorkspaceID, abs))
	return v.screen(), nil
}

// questionMoved draws the document of a question again when the question moved: after its end the page closes.
func (d *docs) questionMoved(ctx context.Context, ev pluginsdk.Event) {
	var q agentsapi.Question
	if err := json.Unmarshal(ev.Payload, &q); err != nil {
		logError(ev.Topic, err)
		return
	}
	logError("draw "+routeAsked, d.h.Invalidate(ctx, q.Workspace, routeAsked, sdui.Params{"question": q.ID}))
}

func gone(err error) bool {
	refusal, ok := pluginsdk.PluginErrorOf(err)
	return ok && refusal.Reason == contract.ReasonGone
}

type askedView struct {
	asker  string
	access string
	kind   string
	doc    docrender.Doc
}

func (v askedView) screen() sdui.Screen {
	if v.kind == "" {
		return sdui.Screen{Tree: sdui.EmptyState(askedClosed, sdui.EmptyProps{Icon: "doc.questionmark"}), Meta: sdui.ScreenMeta{Title: "Document"}}
	}
	header := sdui.Header(v.doc.Title, sdui.HeaderProps{Meta: "From " + v.asker, Badges: []sdui.HeaderBadge{{Text: v.access}}})
	page := sdui.Document("doc", sdui.DocumentProps{HTML: v.doc.HTML, Rev: int(crc32.ChecksumIEEE([]byte(v.doc.HTML)) & 0x7fffffff), Size: sdui.SizeFill, Kind: v.kind, Column: columnOf(v.kind)})
	return sdui.Screen{Tree: sdui.VStack(header, page), Meta: sdui.ScreenMeta{Title: v.doc.Title}}
}
