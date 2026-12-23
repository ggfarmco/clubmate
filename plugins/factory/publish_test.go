package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/boardwire"
	"clubmate/pkg/docext"
)

const testOwner = "fp_0123456789abcdef"

var mayLeave = []string{
	"Board.Title", "Column.ID", "Column.Title", "Column.Kind",
	"Step.ID", "Step.Title", "Step.Role", "Step.Column", "Step.Kind", "Step.SameAgentAs",
	"Gate.Decider", "Gate.When", "Fallback.To", "Move.From", "Move.To",
	"Role.ID", "Role.Title", "Role.Filler", "Role.Agents",
	"Card.Title", "Card.Text", "Card.AcceptWhen", "Card.Conditions", "Card.Step", "Card.State", "Card.Column",
	"Card.Requester", "Card.BroughtBy", "Card.Loops", "Card.Ask", "Card.Why", "Card.Waits",
	"Skip.By", "Skip.Gate", "Attachment.Kind", "Attachment.Title",
	"Ended.Why", "Ended.Reason", "Ended.By", "Landing.Waits",
	"Entry.ID", "Entry.By", "Entry.From", "Entry.To", "Entry.Step", "Entry.Why", "Entry.Text",
	"Request.Step", "Request.Kind", "Request.From", "Request.To", "Request.Decider", "Request.Ask",
	"Verdict.Kind", "Verdict.To", "Verdict.Notes", "Verdict.By",
	"Question.Text", "QuestionLabels.Other", "QuestionLabels.Answer", "QuestionLabels.Send",
	"QuestionField.Key", "QuestionField.Kind", "QuestionField.Title", "QuestionField.Text", "QuestionField.Other",
	"QuestionOption.Value", "QuestionOption.Label", "QuestionOption.Description",
	"spell.Step", "spell.State",
	"Agent.Name", "Agent.Roles",
	"RiskRule.Label", "RiskMark.Label", "RiskMark.Path", "Request.NoFallback", "PastDecision.By", "PastDecision.Kind",
}

type marker struct {
	seen map[string]bool
}

func markOf(field string) string {
	return "mark-" + field + "-end"
}

func (m marker) fill(v reflect.Value, field string) {
	switch v.Kind() {
	case reflect.String:
		m.seen[field] = true
		text := markOf(field)
		if v.Type() == reflect.TypeFor[Address]() {
			text = addrCron + ":" + text
		}
		v.SetString(text)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64:
		v.SetInt(7)
	case reflect.Pointer:
		if v.Type() == reflect.TypeFor[*Board]() {
			return
		}
		v.Set(reflect.New(v.Type().Elem()))
		m.fill(v.Elem(), field)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		m.fill(v.Index(0), field)
	case reflect.Map:
		key, val := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		m.fill(key, field)
		m.fill(val, field)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(key, val)
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			v.Set(reflect.ValueOf(time.Unix(1700000000, 0).UTC()))
			return
		}
		for i := range v.NumField() {
			if f := v.Type().Field(i); f.IsExported() {
				m.fill(v.Field(i), v.Type().Name()+"."+f.Name)
			}
		}
	}
}

func filled[T any](m marker) T {
	var out T
	m.fill(reflect.ValueOf(&out).Elem(), reflect.TypeFor[T]().Name())
	return out
}

func testOutgoing(b Board) outgoing {
	return outgoing{ws: testWS, board: b.ID, who: newScrubber("/Users/me", "/Users/me/dev/app", nil), share: boardShare{Owner: testOwner, Mac: "Mac"}}
}

func TestRecordsHoldNoPrivateMark(t *testing.T) {
	a := newTestApp(t)
	m := marker{seen: map[string]bool{}}

	board, err := a.store.addBoard(t.Context(), testWS, filled[Board](m))
	require.NoError(t, err)
	agent := filled[Agent](m)
	agent, err = a.store.putAgent(t.Context(), testWS, agent, true)
	require.NoError(t, err)
	card := filled[Card](m)
	card.Board = board.ID
	card, err = a.store.addCard(t.Context(), testWS, card)
	require.NoError(t, err)
	card, _, err = a.store.mutateGate(t.Context(), testWS, card.ID, func(_ *Card, put func(Request) Request) error {
		r := filled[Request](m)
		r.ID = ""
		put(r)
		return nil
	})
	require.NoError(t, err)
	held := filled[Card](m)
	held.Board, held.Step, held.Conditions, held.Risk.Rules = board.ID, board.Steps[0].ID, nil, rulesHash(board.Risk)
	held, err = a.store.addCard(t.Context(), testWS, held)
	require.NoError(t, err)
	_, _, err = a.store.mutateGate(t.Context(), testWS, held.ID, func(_ *Card, put func(Request) Request) error {
		put(Request{Kind: requestGate, Step: held.Step, To: userLocal})
		return nil
	})
	require.NoError(t, err)
	for _, kind := range []string{entryPost, entryRetro} {
		e := filled[Entry](m)
		e.Kind = kind
		if kind == entryRetro {
			e.Text, e.Why = "retro-words", "retro-words"
		}
		_, err = a.tl.append(t.Context(), testWS, card.ID, e)
		require.NoError(t, err)
	}
	_, err = a.tl.append(t.Context(), testWS, card.ID, Entry{Kind: entryPost, By: Address("agent:" + agent.ID), Text: "at /Users/me/dev/app/a.go"})
	require.NoError(t, err)
	_, err = a.tl.append(t.Context(), testWS, card.ID, Entry{Kind: entryPost, By: userLocal, Text: "mine"})
	require.NoError(t, err)
	_, err = a.tl.append(t.Context(), testWS, card.ID, Entry{Kind: entryPost, By: "session:agt_1234", Text: "outside"})
	require.NoError(t, err)

	sent, err := a.boardRecords(t.Context(), testOutgoing(board))
	require.NoError(t, err)
	raw, err := json.Marshal(sent.records)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "agt_1234")
	for field := range m.seen {
		if strings.HasPrefix(field, "spell.") || slices.Contains([]string{"Board.ID", "Card.ID", "Card.Board", "Request.ID", "Request.Card", "Agent.ID", "Entry.Kind", "Entry.ID"}, field) {
			continue
		}
		if slices.Contains(mayLeave, field) {
			assert.Contains(t, string(raw), markOf(field), "%s is on the list and does not leave", field)
		} else {
			assert.NotContains(t, string(raw), markOf(field), "%s leaves the Mac and is not on the list", field)
		}
	}
	for _, private := range []string{"retro-words", "/Users/", "user:local", `"Run"`} {
		assert.NotContains(t, string(raw), private)
	}
	assert.Contains(t, string(raw), "person:"+testOwner)
	for _, rec := range sent.records {
		assert.NoError(t, rec.Check())
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func writeFile(t *testing.T, path, text string) string {
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
	return path
}

func linkTo(t *testing.T, path, target string) string {
	require.NoError(t, os.Symlink(target, path))
	return path
}

const onePixel = "\x89PNG\r\n\x1a\n0000"

func TestSharedDocsSayWhyNot(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	app, notes, loose := filepath.Join(dir, "app"), filepath.Join(dir, "notes"), filepath.Join(dir, "loose")
	for _, repo := range []string{app, notes} {
		require.NoError(t, os.MkdirAll(repo, 0o755))
		gitIn(t, repo, "init", "-q")
	}
	writeFile(t, filepath.Join(app, ".gitignore"), "build/\n*.png\n!docs/img/*.png\n")
	require.NoError(t, os.Symlink(notes, filepath.Join(app, "linked")))
	writeFile(t, filepath.Join(app, "docs/img/a.png"), onePixel)
	writeFile(t, filepath.Join(app, "docs/img/ignored/b.png"), onePixel)
	writeFile(t, filepath.Join(app, "docs/img/c.svg"), `<svg><desc>/Users/me/secret/c.svg</desc></svg>`)
	writeFile(t, filepath.Join(notes, "d.png"), onePixel)
	linkTo(t, filepath.Join(app, "docs/img/e.png"), filepath.Join(notes, "d.png"))
	files := map[string]string{
		writeFile(t, filepath.Join(app, "docs/plain.md"), "# Plain\n![a](img/a.png) ![b](img/ignored/b.png) ![c](img/c.svg) ![d](../../notes/d.png) ![e](img/e.png) "+app+"/x.go"): "",
		writeFile(t, filepath.Join(app, "build/page.html"), "<title>A private title</title>"):                                                                                      notIgnored,
		writeFile(t, filepath.Join(app, "docs/.private/x.md"), "# X"):                                                                                                              notHidden,
		writeFile(t, filepath.Join(app, "docs/large.md"), strings.Repeat("a", docext.MaxBytes+1)):                                                                                  notTooLarge,
		writeFile(t, filepath.Join(notes, "plans/plan.md"), "# Plan"):                                                                                                              "",
		writeFile(t, filepath.Join(loose, "loose.md"), "# Loose"):                                                                                                                  notInRepo,
	}
	inner := filepath.Join(app, "build/vendored")
	require.NoError(t, os.MkdirAll(inner, 0o755))
	gitIn(t, inner, "init", "-q")
	nested := writeFile(t, filepath.Join(inner, "x.md"), "# X")
	gitIn(t, app, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "a")
	gitIn(t, app, "worktree", "add", "-q", filepath.Join(app, "build/tree"))
	tree := writeFile(t, filepath.Join(app, "build/tree/y.md"), "# Y")
	stopped := writeFile(t, filepath.Join(app, "stopped/x.md"), "# Stopped")

	a := newTestApp(t)
	a.docDirs = func(context.Context, string) []string { return []string{app, notes, loose} }
	b := a.testBoard(t)
	c := a.testCard(t, b, "dev", stateWorking)
	who := newScrubber("/Users/me", app, nil)

	got := func(sh boardShare, paths ...string) map[string]sharedDoc {
		c.Attachments = nil
		for _, p := range paths {
			c.Attachments = append(c.Attachments, Attachment{Kind: "doc", Path: p})
		}
		out := map[string]sharedDoc{}
		docs, err := a.sharedDocs(t.Context(), testWS, c, "dev", sh, who)
		require.NoError(t, err)
		for _, d := range docs {
			out[d.Path] = d
		}
		require.Len(t, out, len(paths))
		return out
	}

	var paths []string
	for path := range files {
		paths = append(paths, path)
	}
	docs := got(boardShare{}, paths...)
	for path, why := range files {
		assert.Equal(t, why, docs[path].Not, path)
		assert.Equal(t, why, docs[path].Wire.Not, path)
		assert.Equal(t, why == "", docs[path].Wire.SHA256 != "", path)
	}

	assert.Equal(t, "page.html", docs[filepath.Join(app, "build/page.html")].Wire.Title, "the text of a document that stays here does not leave as its title")

	plain := docs[filepath.Join(app, "docs/plain.md")]
	assert.Equal(t, "plain.md", plain.Wire.Place)
	require.Len(t, plain.Wire.Images, 2, "an ignored image and one of another folder stay")
	svg, err := plain.Files[2].bytes(who)
	require.NoError(t, err)
	assert.Equal(t, "<svg><desc>…/c.svg</desc></svg>", string(svg))
	assert.Equal(t, "img/a.png", plain.Wire.Images[0].Place)
	text, err := plain.Files[0].bytes(who)
	require.NoError(t, err)
	assert.Contains(t, string(text), ") x.go")
	assert.NotContains(t, string(text), dir)

	c.Attachments = []Attachment{
		{Kind: "doc", Path: linkTo(t, filepath.Join(app, "docs/out.md"), writeFile(t, filepath.Join(dir, "outside.md"), "# Outside"))},
		{Kind: "doc", Path: linkTo(t, filepath.Join(app, "docs/in.md"), filepath.Join(app, "build/page.html"))},
	}
	linked, err := a.sharedDocs(t.Context(), testWS, c, "dev", boardShare{}, who)
	require.NoError(t, err)
	for _, d := range linked {
		assert.NotEmpty(t, d.Not, d.Path)
		assert.Empty(t, d.Files, "the file behind a link does not leave")
	}

	docs = got(boardShare{}, nested, tree)
	assert.Equal(t, notIgnored, docs[nested].Not, "the repo above ignores the folder of this repo")
	assert.Empty(t, docs[tree].Not, "a worktree is not ignored for where it stands")

	open := boardShare{Folders: []string{filepath.Join(app, "build"), loose}, Hidden: []string{filepath.Join(app, "STOPPED")}}
	page, away := filepath.Join(app, "build/page.html"), filepath.Join(loose, "loose.md")
	docs = got(open, page, away, stopped, filepath.Join(app, "linked/plans/plan.md"))
	assert.Empty(t, docs[page].Not)
	assert.Empty(t, docs[away].Not)
	assert.Equal(t, notStopped, docs[stopped].Not)
	assert.Empty(t, docs[filepath.Join(notes, "plans/plan.md")].Not, "a link leads to the other repo")
}

func TestStepDocsGoUpForEachStepWithANote(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	gitIn(t, dir, "init", "-q")
	doc := writeFile(t, filepath.Join(dir, "final.md"), "# Final")
	a := newTestApp(t)
	a.docDirs = func(context.Context, string) []string { return []string{dir} }
	b := a.testBoard(t)
	c := a.testCard(t, b, "qa", stateWorking)
	_, err = a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryPost, By: "agent:fa_1", Step: "dev", Text: fmt.Sprintf("see `%s`", doc)})
	require.NoError(t, err)
	_, err = a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryMove, By: "agent:fa_1", From: "dev", To: "qa"})
	require.NoError(t, err)

	sent, err := a.changedRecords(t.Context(), testOutgoing(b), []string{c.ID})
	require.NoError(t, err)
	i := slices.IndexFunc(sent.records, func(r boardwire.Record) bool { return r.Key == "docs/"+c.ID+"/dev" })
	require.GreaterOrEqual(t, i, 0)
	require.Len(t, sent.records[i].Blobs, 1)
	assert.Contains(t, sent.files, sent.records[i].Blobs[0])
}
