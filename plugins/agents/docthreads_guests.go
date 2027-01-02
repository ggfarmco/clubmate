package main

import (
	"context"
	"encoding/json"
	"errors"
	"hash/crc32"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"

	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/agents/internal/docthreads"
)

const (
	// routePassage is the page where a guest of a thread reads the passage and answers, and routePassageThread has the words of it. A new
	// message then does not draw the page again.
	routePassage       = "agents.passage"
	routePassageThread = "agents.passage-thread"

	passageTitle = "Question"
)

// threadInvites is docthreads.Invites: the line in Needs you and the notification of a question in a thread.
type threadInvites struct {
	questions *asking.Questions
	moved     func(ctx context.Context, workspace string)
}

func inviteID(i docthreads.Invite) string {
	return asking.QuestionID("doc-thread", i.Workspace, i.Thread, i.Message, i.Person)
}

func (t threadInvites) Put(ctx context.Context, i docthreads.Invite) error {
	err := t.questions.PutThread(ctx, agentsapi.Question{Question: contract.Question{
		ID: inviteID(i), Workspace: i.Workspace, From: contract.QuestionFrom{Person: i.From}, To: i.Person,
		About: contract.QuestionAbout{Thread: i.Thread, Message: i.Message},
	}})
	if errors.Is(err, asking.ErrNoAccess) {
		return docthreads.ErrNoAccess
	}
	return err
}

func (t threadInvites) End(_ context.Context, i docthreads.Invite, hide bool) error {
	return t.questions.EndThread(inviteID(i), hide)
}

func (t threadInvites) Moved(ctx context.Context, workspace string) { t.moved(ctx, workspace) }

// followPeople gives a change of the people to the questions and then to the guests of threads.
func followPeople(ev pluginsdk.Event, h *pluginsdk.Host, questions questionWire, threads *docthreads.Service) {
	questions.peopleChanged(ev)
	var c contract.PeopleChanged
	if err := json.Unmarshal(ev.Payload, &c); err != nil {
		return
	}
	go threads.PeopleChanged(h.Own("compare the guests of documents with the people"), c.Workspaces)
}

// guest draws the two pages of a thread again for its guests.
func (t threadRedraw) guest(ctx context.Context, workspace, thread string) {
	for _, route := range []string{routePassage, routePassageThread} {
		logError("show a thread to its guests", t.host.Invalidate(ctx, workspace, route, sdui.Params{paramThread: thread}))
	}
}

func (r threadRoutes) addGuest(h *pluginsdk.Host) {
	h.Route(routePassage, r.passage)
	h.Route(routePassageThread, r.passageThread)
	h.Blob(routePassageThread, r.guestPicture)
	for name, act := range r.guestActs() {
		h.On(routePassageThread, name, r.byPerson(paramThread, act))
	}
}

func (r threadRoutes) guestActs() map[string]threadFunc {
	return map[string]threadFunc{"reply": r.reply, "seen": r.guestSeen, "later": r.guestLater}
}

// endedWords are the words of a refusal because the thread is not shared with the person, and empty for another error.
func endedWords(err error) string {
	var refused *docthreads.Refusal
	if errors.As(err, &refused) && refused.Code == docthreads.RefuseNotShared {
		return refused.Error()
	}
	return ""
}

// endedPassage is drawn and not refused: a client keeps the last page when a draw fails.
func endedPassage(words string) sdui.Screen {
	return sdui.Screen{Tree: sdui.EmptyState(words, sdui.EmptyProps{Icon: "doc.questionmark"}), Meta: sdui.ScreenMeta{Title: passageTitle}}
}

func (r threadRoutes) passage(ctx context.Context, req pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if err := r.ready(ctx); err != nil {
		return sdui.Screen{}, err
	}
	thread, by := req.Params[paramThread], pluginsdk.AuthorOf(ctx)
	page, err := r.threads.GuestPage(ctx, req.WorkspaceID, by, thread)
	var asked docthreads.Asked
	if err == nil {
		asked, err = r.threads.Asked(ctx, req.WorkspaceID, pluginsdk.PersonOf(by), thread, "")
	}
	if words := endedWords(err); words != "" {
		return endedPassage(words), nil
	}
	if err != nil {
		return sdui.Screen{}, err
	}
	asker := agentsapi.Question{Question: contract.Question{Workspace: req.WorkspaceID, From: contract.QuestionFrom{Person: pluginsdk.PersonOf(page.From)}}}
	header := sdui.Header(page.File, sdui.HeaderProps{Meta: "From " + r.questions.Outside.AskerName(asker)})
	doc := sdui.Document("doc", sdui.DocumentProps{
		HTML: page.HTML, Rev: int(crc32.ChecksumIEEE([]byte(page.HTML)) & 0x7fffffff), Size: sdui.SizeFill, Kind: sdui.DocumentMarkdown, Column: sdui.PageColumn,
		Review: &sdui.ReviewOf{Route: routePassageThread, Thread: thread, Sum: page.Sum},
	})
	doc.When = &sdui.When{Input: sdui.InputPointer}
	phone := sdui.VStack(quoted(asked.Passage), sdui.Text(asked.Text), sdui.MutedText(passageOnMac))
	phone.When = &sdui.When{Input: inputTouch}
	return sdui.Screen{Tree: sdui.VStack(header, doc, phone), Meta: sdui.ScreenMeta{Title: page.File}}, nil
}

// guestAuthor is the node of the author for a guest: it takes the presses, and it says when the access is over.
type guestAuthor struct {
	Guest bool   `json:"guest"`
	Ended string `json:"ended,omitempty"`
}

func (r threadRoutes) passageThread(ctx context.Context, req pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if err := r.ready(ctx); err != nil {
		return sdui.Screen{}, err
	}
	t, err := r.threads.GuestScreen(ctx, req.WorkspaceID, pluginsdk.AuthorOf(ctx), req.Params[paramThread])
	head := guestAuthor{Guest: true, Ended: endedWords(err)}
	ended := head.Ended != ""
	if ended {
		err = nil
	}
	if err != nil {
		return sdui.Screen{}, err
	}
	data, err := json.Marshal(head)
	if err != nil {
		return sdui.Screen{}, err
	}
	nodes := []sdui.Node{sdui.ReviewNode(threadAuthor, string(data), "", sortedNames(r.guestActs())...)}
	if !ended {
		if data, err = json.Marshal(t); err != nil {
			return sdui.Screen{}, err
		}
		nodes = append(nodes, sdui.ReviewNode(threadPrefix+t.ID, string(data), ""))
	}
	return sdui.Screen{Tree: sdui.VStack(nodes...)}, nil
}

func (r threadRoutes) guestPicture(ctx context.Context, req pluginsdk.ScreenRequest, ref string) (pluginsdk.Blob, error) {
	thread, sum, ok := pictureNamed(ref)
	if !ok || thread != req.Params[paramThread] {
		return pluginsdk.Blob{}, pluginsdk.ErrGone
	}
	path, err := r.threads.GuestPicture(ctx, req.WorkspaceID, pluginsdk.AuthorOf(ctx), thread, sum)
	if err != nil {
		return pluginsdk.Blob{}, pluginsdk.ErrGone
	}
	return pluginsdk.Blob{Path: path}, nil
}

func (r threadRoutes) reply(ctx context.Context, a threadAct) (sdui.Result, error) {
	said := docthreads.Said{Workspace: a.WorkspaceID, By: a.by, Thread: a.thread}
	if err := a.read(&said); err != nil {
		return sdui.Result{}, err
	}
	if err := r.threads.Reply(ctx, said); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Value: map[string]string{"thread": a.thread, "message": said.Message, "digest": said.Digest}}, nil
}

func (r threadRoutes) guestSeen(ctx context.Context, a threadAct) (sdui.Result, error) {
	return sdui.Result{}, r.threads.GuestSeen(ctx, a.WorkspaceID, a.by, a.thread, a.press.Message)
}

// guestLater writes nothing and names what waits next. The client leaves the page itself: a step that the core gave would come before the page
// heard that its press was done.
func (r threadRoutes) guestLater(ctx context.Context, a threadAct) (sdui.Result, error) {
	person := pluginsdk.PersonOf(a.by)
	if _, err := r.threads.Asked(ctx, a.WorkspaceID, person, a.thread, ""); err != nil {
		return sdui.Result{}, err
	}
	waiting := r.questions.For(a.WorkspaceID, person)
	next := map[string]string{}
	for _, q := range waiting {
		if q.About.Thread != a.thread {
			continue
		}
		if after, ok := asking.After(waiting, q, false); ok {
			to := questionTarget(after.Question)
			next = map[string]string(to.Params)
		}
		break
	}
	return sdui.Result{Value: next}, nil
}
