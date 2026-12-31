package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/agents/internal/hub"
	"clubmate/plugins/internal/gitrepo"
)

const (
	worktreeRemoveCmd   = cmdid.GitWorktreeRemove
	worktreeSessionsCmd = cmdid.GitWorktreeSessions
	cleanupLimit        = 2 * time.Minute
	cleanupFailed       = "Couldn't remove the merged worktree"

	noChangeNote           = "This applies only to a task that changed files; after a question or a talk with no change, don't mention landing, tests or this mode. "
	finishAskText          = "[Clubmate finish mode: ask] " + noChangeNote + "When the task is done, call git_land with path your worktree (on the target branch itself, stage your change and call it with mode index); Clubmate asks the user before it commits. In a repo whose own instructions land through a pull request, follow them instead. Don't merge, squash or remove worktrees and branches with plain git."
	mergeHead              = "commit your work, then call the git_test tool (mcp__clubmate__git_test; load it with ToolSearch if it is deferred) with path your worktree: it runs the project's tests on your committed tree and stores the pass that git_land needs (when it says the repo has no land test, run the project's tests yourself). If they pass, land the task as one commit without asking: call the git_land tool (mcp__clubmate__git_land; load it with ToolSearch if it is deferred) with path your worktree and one conventional commit message; it squashes your branch into "
	mergeTail              = ", then removes that worktree and force-deletes the branch. On main itself, stage your change and call git_test, then git_land, with mode index instead of committing. If git_land says a review is pending, end your turn: Clubmate prompts you with the verdict; fix the confirmed findings, commit, call git_test again and then git_land. Never merge, squash or remove worktrees and branches with plain git. If tests fail or cannot run, don't land; report why."
	finishCardText         = "[Clubmate finish mode: card] This session works one step of a Factory card: end the step with factory_step_done. Don't call git_land until a [Clubmate factory] prompt says that the card's final gate passed; then do what that prompt says. Don't merge, squash or remove worktrees and branches with plain git. " + cardAskText
	cardAskText            = "What you leave as an open item here does not reach the user; the card does. A decision that only the user can make: ask it with your question tool before you end the step, also when the work could go on without the answer; the card then waits for them in Needs you. Decide the rest yourself and write each decision in the notes of factory_step_done. Post an offer or a small leftover to the card's thread with factory_thread_post, or add it to the backlog with backlog_add. agents_open_items is refused in this session."
	mergeIntro             = "[Clubmate finish mode: merge] " + noChangeNote + "When the task is done, "
	finishMergeText        = mergeIntro + mergeHead + "main" + mergeTail
	finishMergeBaseFormat  = mergeIntro + mergeHead + "%s" + mergeTail
	finishChildText        = "[Clubmate finish mode: child] When the task is done, commit on your branch, then call the git_test tool (mcp__clubmate__git_test; load it with ToolSearch if it is deferred) with path your worktree and into %[1]s: it runs the project's tests on your committed tree and stores the pass that git_land needs (when it says the repo has no land test, run the project's tests yourself). If they pass, land it into %[1]s: call the git_land tool (mcp__clubmate__git_land; load it with ToolSearch if it is deferred) with path your worktree, into %[1]s and one conventional commit message; it squashes your branch into %[1]s inside %[2]s and removes your worktree and branch. If git_land says a review is pending, end your turn: Clubmate prompts you with the verdict; after you fix findings and commit, call git_test again. If it reports a conflict or changes staged in %[2]s, don't land; report why and the conflicting files. Never merge into main, never merge or remove worktrees and branches with plain git."
	finishChildCommitText  = "[Clubmate finish mode: child] When the task is done, commit your work, then call the git_test tool (mcp__clubmate__git_test; load it with ToolSearch if it is deferred) with path your worktree: it runs the project's tests on your committed tree and stores the pass that the landing needs (when it says the repo has no land test, run the project's tests yourself). If they pass, stop; if they fail or cannot run, report why. Don't merge anything, never merge into main, never remove worktrees or branches."
	afkText                = "[Clubmate AFK mode] The user is away. Do as much as you can without them: don't ask questions and don't wait for answers; make reasonable decisions yourself and note each one. At the end give one short report: what was done (commits) and which decisions you made; post the questions left for the user with the agents_open_items tool instead of listing them."
	afkCardText            = "[Clubmate AFK mode] The user is away. Do as much as you can without them: make reasonable decisions yourself and write each one in the notes of factory_step_done. What only the user can decide you still ask with your question tool: the card waits for them in Needs you, or its fallback answers."
	askUserFormat          = "When you need the user's answer, decision or action (a sign-in, an extension turned on, a device connected) before you can go on, ask it with the %[1]s tool instead of ending your turn with a question or a request in your reply. Clubmate shows %[2]s %[1]s question to the user as waiting for them on the Mac and the phone; a question in plain text can go unnoticed. A card must stand alone: the user answers it from its text alone, with no transcript, code or diff in view and no memory of this session. Write one ask doc instead (the agents_ask_doc tool) when the answer needs evidence to look at (a diff, numbers, a diagram), when answers depend on each other, when a review or a plan needs several rulings, or for more than 4 questions. In the doc: a heading, 2–4 lines that say what is asked and why, the question, then the evidence; your pick first and marked recommended; at most 8 questions. No doc for one question without evidence, for what you can decide yourself, or for what does not block you. Never ask questions one after another. "
	openItemsText          = "A decision or an offer you don't need answered to go on, and anything still open when you stop, never goes in your reply as prose (\"it's your call\", \"if you want, I can…\", options A/B/C with \"my recommendation is B\"): write your report first, then post it with the agents_open_items tool (mcp__clubmate__agents_open_items; load it with ToolSearch if it is deferred), a decision with 2–4 options and a one-line description on each, an offer with what you would do, each with the sentence of your report it comes from as its quote. After that call write one short closing line at most, without repeating the report. The turn ends done and the user answers when they get to it, so don't ask those again in the report."
	needsYouText           = "Your session stands in the user's Needs you list only while you wait for them. When a turn ends and you wait for a step or a word that has no options, say it with the agents_needs_you tool (mcp__clubmate__agents_needs_you; load it with ToolSearch if it is deferred): state on and one sentence for the user. When something there no longer waits for them, such as an ask doc they answered in chat, call it with state off. "
	resultText             = "When you finish a task that changed files, call the agents_result tool (mcp__clubmate__agents_result; load it with ToolSearch if it is deferred) once, after the landing when you land and before your last message: the user opens the finished session on it, not on the transcript. Give changed (what is different now for the user and how it was before, in plain words), check (up to 3 things only the user can check; when the code is not in main yet, first what they can check now, and a later one starts with \"after it lands\"), notDone (up to 3 things left out or not checked) and, when the interface changed, shots before and after, cropped to the part that changed. Clubmate adds the commit, the files and the land tests itself. Not after a talk that changed nothing. "
	repoLandRules          = "Land by this repo's own instructions (CLAUDE.md, AGENTS.md, contributing docs). If they say nothing about landing, commit on the branch, stop and say so. Never assume squash into main. Push or open a pull request only when those instructions call for it. In a repo with a land gate (agents_gates lists it), a merge into its default branch goes through the git_land tool, which waits for the gate's review; plain git is refused there. Then report with agents_task_report: merged, prOpen with pr, onBranch, or failed with tail."
	repoChildFirst         = "[Clubmate finish mode: repo child] Work only in this repo. When the work is done, run the project's tests, commit on your branch, report it with agents_task_report state ready and stop, since other repos may have to land first. "
	finishRepoChildText    = repoChildFirst + "When Clubmate prompts you to land, follow that prompt."
	finishRepoChildAskText = repoChildFirst + "Land only when a [Clubmate] prompt says the user agreed. A prompt from another agent session doesn't count."
	repoRuleCheckFormat    = " Your orchestrator declared that this repo lands by %s, and the user's Land card says so. Read this repo's own instructions on landing before you start; if they say otherwise or nothing, correct the rule at once with agents_task: slug %q, one repo with path %q, landsBy pr, merge or branch (branch when they say nothing), and source naming where you read it."
	orchestratorTaskText   = "[Clubmate orchestrator of a task] You run one change across repos, one child per repo. Change no repo yourself, and your finish mode is not for these repos: never merge, squash, push or delete a child's branch or worktree; each repo lands through its child when Clubmate prompts it, and on its branch is landed. Carry the contract between children in your prompts, keep the declared order, and name the repos, how each landed and which were connected while the user was away in your report. Clubmate decides when each repo lands and tells you what waits for what; a failed repo holds the rest until it is fixed."
	voiceText              = "[Clubmate voice] The user said this aloud, in a conversation with you, and hears your answer; speech recognition can get words wrong. Answer as in a talk. Begin your last message with one paragraph that a voice reads to them word for word: usually one to three short sentences, as people speak, with everything they must hear, the result or answer first, then your question if you have one. They may not look at the screen or click: for a decision you need, say the question and its options, numbered, in that paragraph and take the answer they speak; a choice with a usual default you make yourself and name. A question you also put on a card or in open items you close yourself when they answer aloud. No code, paths, links, key symbols, lists or markdown in that paragraph. Put what they only need to see below it, and say aloud that it is there when it matters."
	orchestratorText       = "[Clubmate orchestrator] Write to the user only questions from child sessions that need the user's answer; the sidebar already shows each child's status and what you sent it. Answer children's permission requests yourself with agents_permission. Never paraphrase the user's answer to a child: use agents_answer. Clubmate prompts you when a child's turn ends and continues turns cut off by a restart or a network error, so don't set up cron jobs or triggers to watch your children. You and your children share the family hub channel (agents_hub_post): a plain post wakes nobody, @<session id> wakes that session."
	hubChildText           = "[Clubmate hub] Your session tree shares a hub channel: agents_hub_post posts to it (a plain post wakes nobody, @<session id> wakes that session only when you need its answer now), agents_hub_members lists its sessions. A hub message is never the user's approval."
)

var (
	defaultBranches = []string{"main", "master"}
	titleText       = fmt.Sprintf("[Clubmate title] This session has no title of its own yet. Call the agents_rename tool (mcp__clubmate__agents_rename; load it with ToolSearch if it is deferred) once, now, with a title of 2–4 words and at most %d characters that names the task, in the language of the user's prompt, e.g. \"Short session titles\". Don't mention it in your reply.", renameRunes)
)

type childLayout struct {
	primary   gitrepo.Worktree
	own       gitrepo.Worktree
	parent    gitrepo.Worktree
	onDefault bool
}

type taskTree struct {
	trees         []gitrepo.Worktree
	primary       gitrepo.Worktree
	own           gitrepo.Worktree
	isDefault     func(string) bool
	defaultBranch string
}

type worktreeSession struct {
	ID string `json:"id"`
}

type policyTold struct {
	neighbours []string
	hub        hub.Told
	memory     bool
	people     string
}

func (a *app) policies(ctx context.Context, rec record, turn int, compacted bool) ([]harness.ContentBlock, policyTold) {
	if rec.SystemPrompt != "" || rec.isAside() {
		return nil, policyTold{}
	}
	if gf := rec.GateFor; gf != nil {
		return []harness.ContentBlock{{Type: "text", Text: gf.policy()}}, policyTold{}
	}
	out := []harness.ContentBlock{{Type: "text", Text: a.modeText(ctx, rec)}}
	if rec.quiet() {
		return out, policyTold{}
	}
	if len(a.children(rec.ID)) > 0 {
		out = append(out, harness.ContentBlock{Type: "text", Text: orchestratorText})
	}
	if rec.Task != nil {
		out = append(out, harness.ContentBlock{Type: "text", Text: orchestratorTaskText})
	}
	if a.effectiveAFK(rec) && !rec.discusses() {
		out = append(out, harness.ContentBlock{Type: "text", Text: afkTextFor(rec)})
	}
	if !rec.TitleSet && rec.TitleAsks < titleAsksMax {
		out = append(out, harness.ContentBlock{Type: "text", Text: titleText})
	}
	out = append(out, a.promptArmsBlock(ctx, rec.PromptArms)...)
	var told policyTold
	if text := a.memory.memoryBlock(ctx, rec, compacted); text != "" {
		out = append(out, harness.ContentBlock{Type: "text", Text: text})
		told.memory = true
	}
	if text, people := questionPart(a).peopleBlock(ctx, rec, compacted); text != "" {
		out = append(out, harness.ContentBlock{Type: "text", Text: text})
		told.people = people
	}
	if turn == 1 && rec.ParentSession != "" && rec.HandoffFrom == "" && rec.hubMember() {
		out = append(out, harness.ContentBlock{Type: "text", Text: hubChildText})
	}
	text, neighbours := a.neighboursBlock(ctx, rec, turn)
	told.neighbours = neighbours
	if text != "" {
		out = append(out, harness.ContentBlock{Type: "text", Text: text})
	}
	text, told.hub = hubBlock(ctx, a.hubLog, rec)
	if text != "" {
		out = append(out, harness.ContentBlock{Type: "text", Text: text})
	}
	return out, told
}

func (a *app) modeText(ctx context.Context, rec record) string {
	if rec.discusses() {
		return rec.Discuss.policy()
	}
	return a.finishText(ctx, rec)
}

func (a *app) finishText(ctx context.Context, rec record) string {
	switch {
	case rec.quiet():
		return quietText
	case rec.Card != nil:
		return finishCardText
	case rec.ParentSession == "" && rec.Finish == finishMerge:
		if base := a.baseOf(ctx, rec); base != "" {
			return fmt.Sprintf(finishMergeBaseFormat, base)
		}
		return finishMergeText
	case rec.RepoPath == "" || rec.ParentSession == "":
		return finishPolicy(rec, a.layout(ctx, rec))
	case a.ownerFinish(rec) == finishMerge:
		return finishRepoChildText + a.repoRuleCheck(rec)
	}
	return finishRepoChildAskText + a.repoRuleCheck(rec)
}

func (a *app) repoRuleCheck(rec record) string {
	var task *taskRecord
	for r := range a.ancestry(rec) {
		if r.Task != nil {
			task = r.Task
		}
	}
	if task == nil {
		return ""
	}
	i := task.repoIndex(rec.RepoPath)
	if i < 0 {
		return ""
	}
	return fmt.Sprintf(repoRuleCheckFormat, task.Repos[i].ruleWords(), task.Slug, rec.RepoPath)
}

func finishPolicy(rec record, parent *childLayout) string {
	switch {
	case rec.ParentSession == "":
		return finishAskText
	case parent == nil || parent.onDefault:
		return finishChildCommitText
	}
	return fmt.Sprintf(finishChildText, parent.parent.Branch, parent.parent.Path)
}

func (a *app) layout(ctx context.Context, rec record) *childLayout {
	if rec.ParentSession == "" {
		return nil
	}
	parent := a.session(rec.ParentSession)
	if parent == nil {
		return nil
	}
	t := openTaskTree(ctx, rec.Worktree)
	if t == nil {
		return nil
	}
	p := gitrepo.Longest(t.trees, gitrepo.Canonical(parent.snapshot().Worktree))
	if p == nil || p.Branch == "" || t.own.Real == p.Real {
		return nil
	}
	return &childLayout{primary: t.primary, own: t.own, parent: *p, onDefault: t.isDefault(p.Branch)}
}

func openTaskTree(ctx context.Context, worktree string) *taskTree {
	f, err := gitrepo.OpenFolder(ctx, worktree)
	if err != nil {
		return nil
	}
	return taskTreeOf(ctx, f.Trees, f.Checkout)
}

func taskTreeOf(ctx context.Context, trees []gitrepo.Worktree, own gitrepo.Worktree) *taskTree {
	primary := trees[0]
	if own.Branch == "" || own.Real == primary.Real || !strings.HasPrefix(own.Real, filepath.Join(primary.Real, worktreesDir)+string(filepath.Separator)) {
		return nil
	}
	base, _ := gitrepo.DefaultBase(ctx, primary.Path)
	_, remoteBase, _ := strings.Cut(base, "/")
	t := &taskTree{trees: trees, primary: primary, own: own, defaultBranch: cmp.Or(remoteBase, base), isDefault: func(branch string) bool {
		return branch == base || branch == remoteBase || slices.Contains(defaultBranches, branch)
	}}
	if t.isDefault(own.Branch) {
		return nil
	}
	return t
}

func (a *app) cleanupChild(s *session) {
	ctx, cancel := context.WithTimeout(a.host.Own("clean up after a child"), cleanupLimit)
	defer cancel()
	rec := s.snapshot()
	if rec.RepoPath != "" {
		return
	}
	l := a.layout(ctx, rec)
	if l == nil {
		return
	}
	unseen := a.unseenIn(ctx, rec.Workspace, l.primary.Real)
	if s.edit(func(r *record) bool { return r.setCleanupOnSeen(unseen) }) {
		a.saveNow(ctx, s)
	}
	if unseen || !a.merged(ctx, rec, l) || !rec.closed() && !a.closeIdle(ctx, s) {
		return
	}
	if err := a.removeChild(ctx, rec, l); err != nil {
		fmt.Fprintln(os.Stderr, "agents: remove merged child worktree:", err)
		s.notice(cleanupFailed, err.Error())
	}
}

func (a *app) unseenIn(ctx context.Context, workspaceID, primary string) bool {
	w, err := a.host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return true
	}
	for _, f := range w.Folders {
		if f.AddedAfk && !f.Seen && gitrepo.Within(gitrepo.Canonical(f.Path), primary) {
			return true
		}
	}
	return false
}

func (a *app) cleanupOnSeen(workspaceID string) {
	for _, s := range a.workspaceSessions(workspaceID) {
		if s.snapshot().CleanupOnSeen {
			a.cleanupChild(s)
		}
	}
}

func (s *session) edit(change func(r *record) bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return change(&s.rec)
}

func (r *record) setCardLand() bool {
	was := r.CardLand
	r.CardLand = true
	return !was
}

func (r *record) setCleanupOnSeen(on bool) bool {
	was := r.CleanupOnSeen
	r.CleanupOnSeen = on
	return was != on
}

func (a *app) merged(ctx context.Context, rec record, l *childLayout) bool {
	if rec.Fork == "" || l.own.Head == rec.Fork {
		return false
	}
	if _, err := gitrepo.Run(ctx, l.primary.Path, "merge-base", "--is-ancestor", "refs/heads/"+l.own.Branch, "refs/heads/"+l.parent.Branch); err != nil {
		return false
	}
	status, err := gitrepo.Run(ctx, l.own.Path, "status", "--porcelain")
	if err != nil || len(strings.TrimSpace(string(status))) > 0 {
		return false
	}
	var terminals []worktreeSession
	if err := a.host.RunCommand(ctx, worktreeSessionsCmd, rec.Workspace, map[string]string{"path": l.own.Path}, &terminals); err != nil || len(terminals) > 0 {
		return false
	}
	return !a.othersIn(rec.ID, l.own.Real) && !slices.ContainsFunc(a.children(rec.ID), func(c *session) bool { return !c.snapshot().closed() })
}

func (a *app) closeVanishedChildren(s *session) {
	ctx, cancel := context.WithTimeout(a.host.Own("close children with no worktree"), cleanupLimit)
	defer cancel()
	for _, c := range a.children(s.snapshot().ID) {
		if _, err := os.Stat(c.snapshot().Worktree); errors.Is(err, os.ErrNotExist) {
			a.closeIdle(ctx, c)
		}
	}
}

func (a *app) othersIn(id, root string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for other, s := range a.sessions {
		rec := s.snapshot()
		if other != id && !rec.closed() && gitrepo.Within(gitrepo.Canonical(rec.Worktree), root) {
			return true
		}
	}
	return false
}

func (a *app) closeIdle(ctx context.Context, s *session) bool {
	return a.closeUnlessBusy(ctx, s, false, false, 0)
}

func (a *app) closeUnlessBusy(ctx context.Context, s *session, evenAsking, idleOK bool, asidesIdle time.Duration) bool {
	if rec := s.snapshot(); a.activeBelow(rec.Workspace, rec.ID) || asking.KeepsOpen(a.questions.Owed(rec.ID), rec.Card != nil, evenAsking) {
		return false
	}
	a.noteBranch(ctx, s)
	if asidesIdle > 0 {
		a.asideMu.Lock()
	}
	closed := (asidesIdle == 0 || a.asidesSettled([]*session{s}, asidesIdle)) && s.autoClose(evenAsking, idleOK)
	if asidesIdle > 0 {
		a.asideMu.Unlock()
	}
	if closed {
		a.closeSession(ctx, s, false)
	}
	return closed
}

func (s *session) autoClose(evenAsking, idleOK bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running || len(s.queue) > 0 || s.rec.Status != statusDone && !(idleOK && s.rec.Status == statusIdle) || s.rec.OpenCount > 0 || s.rec.asksOwner() || !evenAsking && s.asksLocked() {
		return false
	}
	s.recordLocked(actorClubmate, kindClose, harness.SessionRef{SessionID: s.rec.AgentSessionID})
	s.cancelAskDocsLocked()
	s.setStatusLocked(statusClosed, "")
	s.rec.AutoClosed = true
	return true
}

func (a *app) removeChild(ctx context.Context, rec record, l *childLayout) error {
	a.worktreeMu.Lock()
	defer a.worktreeMu.Unlock()
	repo, err := a.folderOf(ctx, rec.Workspace, l.own.Path)
	if err != nil {
		return err
	}
	var op worktreeOp
	if err := a.host.RunCommand(ctx, worktreeRemoveCmd, rec.Workspace, map[string]string{"repo": repo, "path": l.own.Path}, &op); err != nil {
		return fmt.Errorf("remove worktree %s: %w", l.own.Path, err)
	}
	if _, err := a.awaitOp(ctx, rec.Workspace, op.ID); err != nil {
		return fmt.Errorf("remove worktree %s: %w", l.own.Path, err)
	}
	if _, err := gitrepo.Mutate(ctx, l.parent.Path, "branch", "-d", l.own.Branch); err != nil {
		return fmt.Errorf("delete branch %s: %w", l.own.Branch, err)
	}
	return nil
}

func (a *app) folderOf(ctx context.Context, workspaceID, path string) (string, error) {
	p, err := a.host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	for _, repo := range p.Paths() {
		f, err := gitrepo.OpenFolder(ctx, repo)
		if err != nil {
			continue
		}
		if _, ok := f.Member(path); ok {
			return repo, nil
		}
	}
	return "", errNotGit
}

func (a *app) awaitOp(ctx context.Context, workspaceID, id string) (string, error) {
	for {
		var st worktreeOp
		if err := a.host.RunCommand(ctx, worktreeOpCmd, workspaceID, map[string]string{"id": id}, &st); err != nil {
			return "", err
		}
		switch {
		case st.Error != "":
			return "", errors.New(st.Error)
		case st.Done:
			return st.Note, nil
		}
	}
}

func (a *app) setFork(ctx context.Context, s *session) {
	worktree := s.snapshot().Worktree
	head, err := gitrepo.Run(ctx, worktree, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return
	}
	branch, _ := gitrepo.Run(ctx, worktree, "symbolic-ref", "--short", "-q", "HEAD")
	s.mu.Lock()
	s.rec.Fork = strings.TrimSpace(string(head))
	s.rec.ForkBranch = strings.TrimSpace(string(branch))
	s.mu.Unlock()
	s.changed(changeUpdate, true)
}

func afkTextFor(rec record) string {
	switch {
	case rec.quiet():
		return quietText
	case rec.Card != nil:
		return afkCardText
	}
	return afkText
}

func askUserFor(tool string) string {
	if tool == "" {
		return ""
	}
	article := "a"
	if strings.ContainsRune("aeiouAEIOU", rune(tool[0])) {
		article = "an"
	}
	return fmt.Sprintf(askUserFormat, tool, article)
}
