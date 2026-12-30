package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/gitapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	landModeBranch     = "branch"
	landModeIndex      = "index"
	landGateCmd        = cmdid.AgentsLandGate
	landDoneCmd        = cmdid.AgentsLandDone
	landCheckCmd       = cmdid.AgentsLandCheck
	landApproved       = "approved"
	nothingToLand      = "%s adds nothing to %s; nothing landed"
	baseGoneText       = "Base %s is gone, landed into %s."
	baseIdleText       = "the branch's base %s is checked out in no worktree: check %s out in a worktree, or pass into to land somewhere else"
	summaryDroppedText = "The commit-msg hook refused the message with the gate's summary (%s); landed without the summary."
	summaryWidth       = 100
)

var (
	errLandMessage   = errors.New("message is required: the commit message of the landed change")
	errLandMode      = errors.New("mode is branch or index")
	errLandOnTarget  = errors.New("this worktree is on the branch it would land into: stage the change and call git_land with mode index")
	errLandNotTarget = errors.New("mode index lands the staged change of a worktree that has the target branch checked out")
	errLandDetached  = errors.New("the worktree is on no branch")
	errLandStaged    = errors.New("the target worktree has staged changes; commit or unstage them first")
	errLandNothing   = errors.New("nothing is staged to land")
	errLandMoved     = errors.New("the target branch moved while landing; call git_land again")
	errLandTree      = errors.New("the squashed result differs from the reviewed one; call git_land again")
	errLandHook      = errors.New("the repo's commit hook changed the committed tree")
	errNoLandTarget  = errors.New("no worktree has the target branch checked out")
	errLandIntoCase  = errors.New("into names a branch in a different case; pass its exact name")
	paragraphBreak   = regexp.MustCompile(`\n[ \t]*\n`)
	bulletPrefix     = regexp.MustCompile(`^([-*]|\d+[.)]) `)
)

type commitFailed struct{ err error }

func (e commitFailed) Error() string { return e.err.Error() }

func (e commitFailed) Unwrap() error { return e.err }

type landGateCall struct {
	Session  string `json:"session"`
	Target   string `json:"target"`
	Worktree string `json:"worktree"`
	Into     string `json:"into"`
	Source   string `json:"source"`
	Head     string `json:"head"`
	Old      string `json:"old"`
	Tree     string `json:"tree"`
	Commit   string `json:"commit,omitempty"`

	SourceTree string `json:"sourceTree,omitempty"`
	Tested     bool   `json:"tested,omitempty"`
	Note       string `json:"note,omitempty"`
	Default    bool   `json:"default,omitempty"`
}

type landCheckCall struct {
	Session  string `json:"session"`
	Worktree string `json:"worktree"`
}

type landCheckReply struct {
	Refuse string   `json:"refuse"`
	Busy   []string `json:"busy"`
	Waits  bool     `json:"waits"`
}

type landGateReply struct {
	State      string `json:"state"`
	Text       string `json:"text"`
	Summary    string `json:"summary"`
	Neighbours string `json:"neighbours"`
}

type landResult struct {
	Commit  string `json:"commit,omitempty"`
	Into    string `json:"into"`
	Source  string `json:"source,omitempty"`
	Removed bool   `json:"removed,omitempty"`
	Note    string `json:"note,omitempty"`
}

type landPlan struct {
	folder *folder
	own    gitrepo.Worktree
	target gitrepo.Worktree
	into   string
	source string
	head   string
	old    string
	tree   string
	src    string
	note   string
	keep   bool
	caller string
	busy   []string
	waits  bool

	receipt *testReceipt
}

type landLocks struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func (l *landLocks) of(key string) *sync.Mutex {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.locks == nil {
		l.locks = map[string]*sync.Mutex{}
	}
	m, ok := l.locks[key]
	if !ok {
		m = &sync.Mutex{}
		l.locks[key] = m
	}
	return m
}

func (p *landPlan) lockKey() string {
	return p.target.Real + "\x00" + p.into
}

func lockedPlan(ctx context.Context, a *app, c call) (*landPlan, func(), error) {
	p, err := planLand(ctx, a, c)
	for err == nil {
		if err = a.checkLandReceipt(ctx, c, p); err != nil {
			break
		}
		if err = a.checkLandTree(ctx, p); err != nil {
			break
		}
		key, src, receipt := p.lockKey(), p.src, p.receipt
		lock := a.lands.of(key)
		lock.Lock()
		if p, err = planLand(ctx, a, c); err == nil && p.lockKey() == key && p.src == src {
			if err = a.checkLandTree(ctx, p); err == nil {
				p.receipt = receipt
				return p, lock.Unlock, nil
			}
		}
		lock.Unlock()
	}
	return nil, nil, err
}

func landCommand(ctx context.Context, a *app, c call) (any, error) {
	p, unlock, err := lockedPlan(ctx, a, c)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if c.agent {
		var check landCheckReply
		if err := c.h.RunCommand(ctx, landCheckCmd, c.workspaceID, landCheckCall{Session: c.caller, Worktree: p.own.Path}, &check); err != nil {
			return nil, err
		}
		if check.Refuse != "" {
			return nil, errors.New(check.Refuse)
		}
		p.busy, p.waits = check.Busy, check.Waits
	}
	if p.tree == "" {
		return p.cleanup(ctx, a, c.h, c.workspaceID, landResult{Into: p.into, Source: p.source, Note: fmt.Sprintf(nothingToLand, p.source, p.into)}), nil
	}
	gate := landGateCall{Session: c.caller, Target: p.target.Path, Worktree: p.own.Path, Into: p.into, Source: p.source, Head: p.head, Old: p.old, Tree: p.tree}
	var summary, neighbours string
	if c.agent {
		var reply landGateReply
		if err := c.h.RunCommand(ctx, landGateCmd, c.workspaceID, gate, &reply); err != nil {
			return nil, err
		}
		if reply.State != landApproved {
			return nil, errors.New(reply.Text)
		}
		summary, neighbours = strings.TrimSpace(reply.Summary), strings.TrimSpace(reply.Neighbours)
	}
	commit, note, err := p.commitWithSummary(ctx, c.args.Message, summary)
	if err != nil {
		return nil, err
	}
	def, err := gitrepo.DefaultBranch(ctx, p.folder.Trees[0].Path)
	logError("default branch of "+p.folder.Repo, err)
	isDefault := err == nil && p.into == def
	if c.agent {
		gate.Commit, gate.SourceTree, gate.Default = commit, p.src, isDefault
		if p.receipt != nil {
			gate.Tested, gate.Note = true, p.receipt.Note
		}
		logError("record landing", c.h.RunCommand(ctx, landDoneCmd, c.workspaceID, gate, nil))
	}
	publish(ctx, c.h, topicLanded, gitapi.Landed{Workspace: c.workspaceID, Repo: p.folder.Repo, Branch: p.source, Into: p.into, Commit: commit, Session: c.caller, Subject: texts.FirstLine(c.args.Message), Default: isDefault})
	return p.cleanup(ctx, a, c.h, c.workspaceID, landResult{Commit: commit, Into: p.into, Source: p.source, Note: strings.Join(slices.DeleteFunc([]string{strings.TrimSpace(p.note), strings.TrimSpace(note), neighbours}, func(s string) bool { return s == "" }), " ")}), nil
}

func planLand(ctx context.Context, a *app, c call) (*landPlan, error) {
	args := c.args
	if strings.TrimSpace(args.Message) == "" {
		return nil, errLandMessage
	}
	mode := cmp.Or(args.Mode, landModeBranch)
	if mode != landModeBranch && mode != landModeIndex {
		return nil, errLandMode
	}
	if !filepath.IsAbs(args.Path) {
		return nil, errRelativePath
	}
	f, own, err := folderOf(ctx, c, args.Path)
	if err != nil {
		return nil, err
	}
	p := &landPlan{folder: f, own: own, caller: c.caller}
	var oldTree string
	if p.into, p.note, p.target, p.old, oldTree, err = a.landTarget(ctx, c, f, own, mode); err != nil {
		return nil, err
	}
	if mode == landModeIndex {
		if own.Real != p.target.Real {
			return nil, errLandNotTarget
		}
		if p.tree, err = writeTree(ctx, own.Path); err != nil {
			return nil, err
		}
		if p.tree == oldTree {
			return nil, errLandNothing
		}
		p.src = p.tree
		return p, nil
	}
	switch {
	case own.Branch == "":
		return nil, errLandDetached
	case own.Branch == p.into:
		return nil, errLandOnTarget
	}
	p.source = own.Branch
	def, _ := gitrepo.DefaultBranch(ctx, f.Trees[0].Path)
	p.keep = p.source == def || own.Real == f.Trees[0].Real
	if p.head, err = revParse(ctx, own.Path, headsPrefix+p.source); err != nil {
		return nil, err
	}
	if p.src, err = revParse(ctx, own.Path, p.head+"^{tree}"); err != nil {
		return nil, err
	}
	if p.tree, err = mergeTree(ctx, p.target.Path, p.old, p.head, p.into); err != nil {
		return nil, err
	}
	if p.tree == oldTree {
		p.tree = ""
	}
	return p, nil
}

func (a *app) landTarget(ctx context.Context, c call, f *folder, own gitrepo.Worktree, mode string) (into, note string, target gitrepo.Worktree, old, oldTree string, err error) {
	into = c.args.Into
	if into == "" {
		if into, note, err = a.defaultInto(ctx, c.h, f, own, mode); err != nil {
			return
		}
	}
	if err = exactInto(ctx, own.Path, into); err != nil {
		return
	}
	i := slices.IndexFunc(f.Trees, func(t gitrepo.Worktree) bool { return t.Branch == into && !t.Bare })
	if i < 0 {
		err = fmt.Errorf("%w: %s", errNoLandTarget, into)
		return
	}
	target = f.Trees[i]
	if old, err = revParse(ctx, target.Path, headsPrefix+into); err != nil {
		return
	}
	oldTree, err = revParse(ctx, target.Path, old+"^{tree}")
	return
}

func (a *app) defaultInto(ctx context.Context, h *pluginsdk.Host, f *folder, own gitrepo.Worktree, mode string) (string, string, error) {
	var b baseResult
	if mode == landModeBranch && own.Branch != "" {
		var err error
		if b, err = a.base(ctx, h, f.Folder, own.Branch); err != nil {
			return "", "", err
		}
	}
	if b.Live {
		return b.Base, "", nil
	}
	def, err := gitrepo.DefaultBranch(ctx, f.Trees[0].Path)
	if err != nil || b.Base == "" {
		return def, "", err
	}
	return intoWithoutBase(ctx, f, b.Base, def)
}

func intoWithoutBase(ctx context.Context, f *folder, base, def string) (string, string, error) {
	exists, err := refExists(ctx, f.Trees[0].Path, headsPrefix+base)
	if err != nil {
		return "", "", err
	}
	if exists {
		return "", "", fmt.Errorf(baseIdleText, base, base)
	}
	return def, fmt.Sprintf(baseGoneText, base, def), nil
}

func folderOf(ctx context.Context, c call, path string) (*folder, gitrepo.Worktree, error) {
	var found *folder
	var tree gitrepo.Worktree
	err := eachFolder(ctx, c.h, c.workspaceID, func(f *folder) error {
		if t, ok := f.Member(path); ok && found == nil {
			found, tree = f, t
		}
		return nil
	})
	if err == nil && found == nil {
		err = fmt.Errorf("%s is not a worktree of a git folder of this workspace", path)
	}
	return found, tree, err
}

func (p *landPlan) commit(ctx context.Context, message string) (string, error) {
	dir := p.target.Path
	if head, err := revParse(ctx, dir, currentHead); err != nil || head != p.old {
		return "", errLandMoved
	}
	if p.source != "" {
		if _, err := run(ctx, dir, "diff", "--cached", "--quiet"); err != nil {
			return "", errLandStaged
		}
		if _, err := mutate(ctx, dir, "merge", "--squash", p.head); err != nil {
			p.undo(ctx)
			return "", err
		}
	}
	if tree, err := writeTree(ctx, dir); err != nil || tree != p.tree {
		if p.source != "" {
			p.undo(ctx)
		}
		return "", errLandTree
	}
	if _, err := mutate(ctx, dir, "commit", "-q", "-m", message); err != nil {
		if p.source != "" {
			p.undo(ctx)
		}
		return "", commitFailed{err}
	}
	commit, err := revParse(ctx, dir, currentHead)
	if err != nil {
		return "", err
	}
	tree, err := revParse(ctx, dir, commit+"^{tree}")
	if err != nil {
		return "", err
	}
	if tree != p.tree {
		return "", p.uncommit(ctx, commit, tree)
	}
	return commit, nil
}

func (p *landPlan) commitWithSummary(ctx context.Context, message, summary string) (string, string, error) {
	if summary == "" {
		commit, err := p.commit(ctx, message)
		return commit, "", err
	}
	full, err := withSummary(ctx, p.target.Path, message, summary)
	if err != nil {
		return "", "", err
	}
	commit, err := p.commit(ctx, full)
	failed, ok := errors.AsType[commitFailed](err)
	if !ok || ctx.Err() != nil || !msgHookRefuses(ctx, p.target.Path, full) {
		return commit, "", err
	}
	commit, err = p.commit(ctx, message)
	if errors.Is(err, errLandMoved) || errors.Is(err, errLandStaged) || errors.Is(err, errLandTree) {
		return "", "", failed
	}
	if err != nil {
		return "", "", err
	}
	return commit, fmt.Sprintf(summaryDroppedText, texts.FirstLine(failed.Error())), nil
}

func msgHookRefuses(ctx context.Context, dir, message string) bool {
	var hookErr error
	err := withMessageFile(message, func(path string) error {
		_, hookErr = mutate(ctx, dir, "hook", "run", "--ignore-missing", "commit-msg", "--", path)
		return nil
	})
	return err == nil && hookErr != nil && ctx.Err() == nil
}

func withMessageFile(message string, fn func(path string) error) error {
	file, err := os.CreateTemp("", "clubmate-land-*.txt")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(message + "\n")
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return fn(file.Name())
}

func withSummary(ctx context.Context, dir, message, summary string) (string, error) {
	message = strings.TrimSpace(strings.ReplaceAll(message, "\r\n", "\n"))
	summary = wrapText(strings.ReplaceAll(summary, "\r\n", "\n"), summaryWidth)
	trailers, err := hasTrailers(ctx, dir, message)
	if err != nil {
		return "", err
	}
	loc := paragraphBreak.FindAllStringIndex(message, -1)
	if !trailers || len(loc) == 0 {
		return message + "\n\n" + summary, nil
	}
	last := loc[len(loc)-1]
	return message[:last[0]] + "\n\n" + summary + "\n\n" + message[last[1]:], nil
}

func hasTrailers(ctx context.Context, dir, message string) (bool, error) {
	var found bool
	err := withMessageFile(message, func(path string) error {
		out, err := run(ctx, dir, "interpret-trailers", "--parse", "--no-divider", path)
		found = strings.TrimSpace(string(out)) != ""
		return err
	})
	return found, err
}

func wrapText(text string, width int) string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		out = append(out, wrapLine(strings.TrimRight(line, " \t"), width)...)
	}
	return strings.Join(out, "\n")
}

func wrapLine(line string, width int) []string {
	if utf8.RuneCountInString(line) <= width {
		return []string{line}
	}
	body := strings.TrimLeft(line, " \t")
	indent := line[:len(line)-len(body)]
	hang := indent + strings.Repeat(" ", len(bulletPrefix.FindString(body)))
	words := strings.Fields(body)
	if len(words) == 0 {
		return []string{""}
	}
	lines := []string{indent + words[0]}
	for _, w := range words[1:] {
		cur := &lines[len(lines)-1]
		if utf8.RuneCountInString(*cur)+1+utf8.RuneCountInString(w) > width {
			lines = append(lines, hang+w)
			continue
		}
		*cur += " " + w
	}
	return lines
}

func (p *landPlan) uncommit(ctx context.Context, commit, tree string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	dir := p.target.Path
	changed, err := diffNames(ctx, dir, p.tree, tree)
	if err != nil {
		return errors.Join(errLandHook, err)
	}
	hook := fmt.Errorf("%w (%s)", errLandHook, strings.Join(changed, ", "))
	parent, err := revParse(ctx, dir, commit+"^")
	if err != nil {
		return errors.Join(hook, err)
	}
	if parent != p.old {
		return fmt.Errorf("%w; kept commit %s on %s: its parent is not %s", hook, commit, p.into, p.old)
	}
	if _, err := mutateInert(ctx, dir, "update-ref", headsPrefix+p.into, p.old, commit); err != nil {
		return fmt.Errorf("%w; kept commit %s on %s: %w", hook, commit, p.into, err)
	}
	if p.source == "" {
		if _, err := mutate(ctx, dir, "read-tree", "-m", p.tree); err != nil {
			return fmt.Errorf("%w; %s is back at %s but the staged change is not: %w", hook, p.into, p.old, err)
		}
		return fmt.Errorf("%w; undone: %s is back at %s and the change is staged again; stage what belongs to it and call git_land again", hook, p.into, p.old)
	}
	squashed, err := diffNames(ctx, dir, p.old, p.tree)
	if err == nil {
		_, err = mutate(ctx, dir, append([]string{"restore", "--source=" + p.old, "--staged", "--worktree", "--"}, squashed...)...)
	}
	if err == nil {
		_, err = mutate(ctx, dir, "read-tree", "-m", p.old)
	}
	if err != nil {
		return fmt.Errorf("%w; %s is back at %s but the squash stays in %s: %w", hook, p.into, p.old, dir, err)
	}
	return fmt.Errorf("%w; undone: %s is back at %s, the squash is taken out and other files are as they were; commit what belongs to the change on %s and call git_land again", hook, p.into, p.old, p.source)
}

func (p *landPlan) undo(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	_, err := mutate(ctx, p.target.Path, "reset", "-q", "--merge")
	logError("undo squash", err)
}

func (p *landPlan) cleanup(ctx context.Context, a *app, h *pluginsdk.Host, workspaceID string, res landResult) landResult {
	if p.source == "" || p.keep {
		return res
	}
	top := p.folder.Trees[0].Path
	if head, err := revParse(ctx, p.own.Path, currentHead); err != nil || head != p.head {
		res.Note = strings.TrimSpace(res.Note + " Kept the worktree and branch: " + p.source + " moved after the landing.")
		return res
	}
	use, err := worktreeUsers(ctx, h, workspaceID, p.own.Path)
	if err == nil && len(use.editors) > 0 {
		p.markKept(ctx, h, workspaceID, false)
		res.Note = strings.TrimSpace(res.Note + " Kept the worktree and branch: it is open in the editor; Clubmate removes it once the editor lets it go or no device has shown it for 10 minutes, or you remove it from the app.")
		return res
	}
	if err != nil || len(use.terminals) > 0 {
		res.Note = strings.TrimSpace(res.Note + " Kept the worktree and branch: terminals still run in it.")
		return res
	}
	if len(p.busy) > 0 {
		res.Note = strings.TrimSpace(res.Note + " Kept the worktree and branch: an agent turn still runs in it (" + strings.Join(p.busy, ", ") + ").")
		return res
	}
	if p.waits {
		p.markKept(ctx, h, workspaceID, true)
		res.Note = strings.TrimSpace(res.Note + " The worktree and branch stay until your turn ends; Clubmate removes them then.")
		return res
	}
	if _, err := mutate(ctx, top, "worktree", "remove", p.own.Path); err != nil {
		res.Note = strings.TrimSpace(res.Note + " Kept the worktree: " + err.Error())
		return res
	}
	res.Removed = true
	logError("vacate "+p.own.Path, consumers{h: h, workspaceID: workspaceID}.vacating(ctx, p.own.Path, p.own.Path, p.caller))
	logError("drop base of "+p.own.Path, h.StorageDelete(ctx, baseTreeKey(p.own.Real)))
	err = forceDeleteBranch(ctx, top, p.source, p.head)
	a.dropBaseIfGone(ctx, h, p.folder.Trees[0], p.source)
	if errors.Is(err, errBranchMoved) {
		res.Note = strings.TrimSpace(res.Note + " Kept the branch: " + p.source + " moved after the landing.")
	} else if err != nil {
		res.Note = strings.TrimSpace(res.Note + " Kept the branch: " + err.Error())
	}
	return res
}

func exactInto(ctx context.Context, dir, into string) error {
	out, err := run(ctx, dir, "for-each-ref", "--format=%(refname)", headsPrefix)
	if err != nil {
		return err
	}
	other := ""
	for line := range strings.Lines(string(out)) {
		branch := strings.TrimPrefix(strings.TrimSpace(line), headsPrefix)
		if branch == into {
			return nil
		}
		if strings.EqualFold(branch, into) {
			other = branch
		}
	}
	if other != "" {
		return fmt.Errorf("%w: %s is %s", errLandIntoCase, into, other)
	}
	return nil
}

func revParse(ctx context.Context, dir, rev string) (string, error) {
	out, err := run(ctx, dir, "rev-parse", "-q", "--verify", rev)
	return strings.TrimSpace(string(out)), err
}

func diffNames(ctx context.Context, dir, from, to string) ([]string, error) {
	out, err := run(ctx, dir, "diff", "--name-only", "-z", "--no-renames", from, to)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00"), nil
}

func writeTree(ctx context.Context, dir string) (string, error) {
	out, err := run(ctx, dir, "write-tree")
	return strings.TrimSpace(string(out)), err
}

func mergeTree(ctx context.Context, dir, old, head, into string) (string, error) {
	out, err := gitrepo.Run(ctx, dir, "merge-tree", "--write-tree", "--no-messages", "--name-only", old, head)
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if ee, ok := errors.AsType[*exec.ExitError](err); ok && ee.ExitCode() == 1 && len(lines) > 1 {
		return "", fmt.Errorf("it conflicts with %s in %s; rebase onto %s first", into, strings.Join(lines[1:], ", "), into)
	}
	if err != nil {
		return "", gitError(out, err)
	}
	return lines[0], nil
}
