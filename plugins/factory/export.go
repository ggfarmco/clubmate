package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
)

const (
	fileVersion      = 1
	maxImportBytes   = 1 << 20
	exportExtension  = ".json"
	importedTitle    = "Imported board"
	templateImported = "imported"
	addrUserShort    = "user"

	textImportEnds = "The file asks for pull requests. They are off: only the user switches them on, in Merge settings."
)

var (
	errImportSource    = errors.New("invalid_params: give json or path, not both and not neither")
	errImportVersion   = fmt.Errorf("invalid_params: the file is not a Factory board file: \"factory\" must be %d", fileVersion)
	errImportTooBig    = fmt.Errorf("invalid_params: the file is longer than %d bytes", maxImportBytes)
	errAgentImportLive = errors.New("an agent session cannot import into a live board: only the user can")
	errNoFolder        = errors.New("invalid_params: the workspace has no folder: give an absolute path")
	errOutsideFolders  = errors.New("the path is outside the workspace folders")
	errExportName      = fmt.Errorf("invalid_params: the file name must end with %s", exportExtension)
	errNotRegular      = errors.New("invalid_params: the path is not a regular file")
	errNotExport       = errors.New("invalid_params: the file exists and is not a Factory board file: it is not overwritten")
)

type exportArgs struct {
	Board string `json:"board"`
	Path  string `json:"path"`
}

type exportWritten struct {
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

type importArgs struct {
	Path  string `json:"path"`
	JSON  string `json:"json"`
	Board string `json:"board"`
	Edit  *int   `json:"edit"`
}

type importReply struct {
	Board         Board    `json:"board"`
	UnknownAgents []string `json:"unknownAgents"`
	MissingBase   string   `json:"missingBase,omitempty"`
	Note          string   `json:"note,omitempty"`
}

type boardFile struct {
	Factory int       `json:"factory"`
	Board   fileBoard `json:"board"`
}

type fileBoard struct {
	Title          string      `json:"title"`
	Columns        []Column    `json:"columns"`
	Steps          []fileStep  `json:"steps"`
	Moves          []Move      `json:"moves"`
	Gates          []fileGate  `json:"gates"`
	Roles          []fileRole  `json:"roles"`
	Sources        []sourceArg `json:"sources"`
	Automation     Automation  `json:"automation"`
	OutsideWakeCap int         `json:"outsideWakeCap"`
	Risk           []RiskRule  `json:"risk,omitempty"`
	Base           string      `json:"base,omitempty"`
	BranchName     string      `json:"branchName,omitempty"`
	Ends           string      `json:"ends,omitempty"`
}

type fileStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Role   string `json:"role,omitempty"`
	Column string `json:"column"`
	Kind   string `json:"kind,omitempty"`
	Code   bool   `json:"code,omitempty"`

	SameAgentAs  string   `json:"sameAgentAs,omitempty"`
	Experts      []string `json:"experts,omitempty"`
	Instructions string   `json:"instructions,omitempty"`
}

type fileGate struct {
	Step     string        `json:"step"`
	Decider  string        `json:"decider,omitempty"`
	When     []string      `json:"when,omitempty"`
	Fallback *fileFallback `json:"fallback,omitempty"`
	Final    bool          `json:"final,omitempty"`

	Committee *Committee `json:"committee,omitempty"`
}

type fileFallback struct {
	After string `json:"after"`
	To    string `json:"to"`
}

type fileRole struct {
	ID     string    `json:"id"`
	Title  string    `json:"title"`
	Filler string    `json:"filler,omitempty"`
	Agents *[]string `json:"agents,omitempty"`

	Instructions string `json:"instructions,omitempty"`
}

func exportCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args exportArgs) (any, error) {
	ws := cmd.WorkspaceID
	b, ok := a.store.board(ws, args.Board)
	if !ok {
		return nil, errBoardNotFound
	}
	var target string
	if args.Path != "" {
		var err error
		if target, err = a.writablePath(ctx, ws, args.Path); err != nil {
			return nil, err
		}
	}
	if err := a.store.ensure(ctx, ws); err != nil {
		return nil, err
	}
	refs := a.store.agents(ws)
	file := exportBoard(b, refs)
	if target == "" {
		return file, nil
	}
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return nil, err
	}
	raw = append(raw, '\n')
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := files.Replace(target, raw, 0o644); err != nil {
		return nil, err
	}
	return exportWritten{Path: target, Bytes: len(raw)}, nil
}

func importCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args importArgs) (any, error) {
	switch cmd.Via {
	case "", pluginsdk.ViaRemote, pluginsdk.ViaCore:
	default:
		return nil, errPluginBoard
	}
	user := isUser(cmd)
	if (args.Path == "") == (args.JSON == "") {
		return nil, errImportSource
	}
	ws := cmd.WorkspaceID
	raw, err := a.importBytes(ctx, ws, args, user)
	if err != nil {
		return nil, err
	}
	file, err := parseBoardFile(raw)
	if err != nil {
		return nil, err
	}
	if err := a.store.ensure(ctx, ws); err != nil {
		return nil, err
	}
	refs := a.store.agents(ws)
	people, err := a.peopleFor(ctx, ws, file.Board.people())
	if err != nil {
		return nil, err
	}
	res := resolver{refs: refs, people: people, board: args.Board}
	write, steps, err := res.write(file.Board)
	if err != nil {
		return nil, err
	}
	missing, err := a.dropMissingBase(ctx, ws, args.Board, &write)
	if err != nil {
		return nil, err
	}
	write.by = a.poster(ctx, cmd, "", user)
	var before, b Board
	if args.Board != "" {
		write.Board, write.Edit, write.fromFile = args.Board, args.Edit, true
		before, b, err = a.writeBoard(ctx, cmd, write, steps, !user)
	} else {
		var asked any
		b, asked, err = a.importDraft(ctx, cmd, write, steps, file.Board.Title, res.unknown)
		if asked != nil {
			return asked, err
		}
	}
	if err != nil {
		return nil, err
	}
	unknown := res.unknown
	if unknown == nil {
		unknown = []string{}
	}
	reply := importReply{Board: b, UnknownAgents: unknown, MissingBase: missing}
	if p := b.EndsProposed; p != nil && p.Ends == endsPR {
		reply.Note = textImportEnds
	}
	return reply.forAgent(a.boardAnswer(cmd, before, b)), nil
}

func (a *app) dropMissingBase(ctx context.Context, ws, board string, write *boardWriteArgs) (string, error) {
	if write.Base = trimmed(write.Base); write.Base == nil {
		return "", nil
	}
	b, ok := a.store.board(ws, board)
	if !ok && board != "" {
		return "", errBoardNotFound
	}
	err := a.checkBase(ctx, ws, b.Repo, *write.Base, b.Ends == endsPR)
	if bad, ok := errors.AsType[baseError](err); ok && bad.Kind != baseBadName {
		write.Base = nil
		return bad.Branch, nil
	}
	return "", err
}

func exportBoard(b Board, refs []Agent) boardFile {
	out := fileBoard{
		Title:          b.Title,
		Columns:        orEmpty(b.Columns),
		Steps:          make([]fileStep, 0, len(b.Steps)),
		Moves:          orEmpty(b.Moves),
		Gates:          []fileGate{},
		Roles:          make([]fileRole, 0, len(b.Roles)),
		Sources:        make([]sourceArg, 0, len(b.Source)),
		Automation:     b.Automation,
		OutsideWakeCap: b.OutsideWakeCap,
		Risk:           slices.Clone(b.Risk),
		Base:           b.Base,
		BranchName:     b.BranchName,
		Ends:           b.Ends,
	}
	for _, s := range b.Steps {
		out.Steps = append(out.Steps, fileStep{ID: s.ID, Title: s.Title, Role: s.Role, Column: s.Column, Kind: s.Kind, Code: s.Code, SameAgentAs: s.SameAgentAs, Experts: slices.Clone(s.Experts), Instructions: s.Instructions})
		if s.Gate != nil {
			out.Gates = append(out.Gates, exportGate(s.ID, *s.Gate, refs))
		}
	}
	for _, r := range b.Roles {
		out.Roles = append(out.Roles, fileRole{ID: r.ID, Title: r.Title, Filler: encodeAddress(r.Filler, refs), Agents: exportAgents(r, refs), Instructions: r.Instructions})
	}
	for _, item := range slices.Sorted(maps.Keys(b.Source)) {
		src := b.Source[item]
		out.Sources = append(out.Sources, sourceArg{Item: item, Kind: src.Kind, Words: src.Words})
	}
	return boardFile{Factory: fileVersion, Board: out}
}

func exportAgents(r Role, refs []Agent) *[]string {
	if r.Agents == nil {
		return nil
	}
	names := make([]string, 0, len(*r.Agents))
	for _, id := range *r.Agents {
		name, _ := agentName(refs, id)
		names = append(names, cmp.Or(name, id))
	}
	return &names
}

func exportGate(step string, g Gate, refs []Agent) fileGate {
	out := fileGate{Step: step, Decider: encodeAddress(g.Decider, refs), When: slices.Clone(g.When), Final: g.Final, Committee: g.Committee.clone()}
	if g.Fallback != nil {
		out.Fallback = &fileFallback{After: g.Fallback.After.String(), To: encodeAddress(g.Fallback.To, refs)}
	}
	return out
}

func encodeAddress(a Address, refs []Agent) string {
	kind, ref, err := ParseAddress(string(a))
	if err != nil {
		return string(a)
	}
	switch {
	case kind == addrUser && ref == "local":
		return addrUserShort
	case kind == addrAgent:
		if name, ok := agentName(refs, ref); ok {
			return addrAgent + ":" + name
		}
	}
	return string(a)
}

type resolver struct {
	refs    []Agent
	people  []contract.Member
	board   string
	unknown []string
}

func (r *resolver) write(b fileBoard) (boardWriteArgs, []Step, error) {
	steps, err := r.steps(b)
	if err != nil {
		return boardWriteArgs{}, nil, err
	}
	roles := make([]roleArg, 0, len(b.Roles))
	for _, fr := range b.Roles {
		roles = append(roles, roleArg{ID: fr.ID, Title: fr.Title, Filler: r.address(fr.Filler), Agents: r.agents(fr.Agents), Instructions: &fr.Instructions})
	}
	columns, moves, sources := slices.Clone(b.Columns), slices.Clone(b.Moves), slices.Clone(b.Sources)
	on, perDay, wakeCap := b.Automation.On, b.Automation.PerDay, b.OutsideWakeCap
	risk := slices.Clone(b.Risk)
	var base, name *string
	if b.Base != "" {
		base = &b.Base
	}
	if b.BranchName != "" {
		name = &b.BranchName
	}
	var ends *string
	if b.Ends != "" {
		if _, err := readEnds(&b.Ends); err != nil {
			return boardWriteArgs{}, nil, err
		}
		ends = &b.Ends
	}
	return boardWriteArgs{
		Steps:          &[]stepArg{},
		Moves:          &moves,
		Roles:          &roles,
		Columns:        &columns,
		Sources:        &sources,
		AutomationOn:   &on,
		PerDay:         &perDay,
		OutsideWakeCap: &wakeCap,
		Risk:           &risk,
		Base:           base,
		BranchName:     name,
		Ends:           ends,
		literal:        true,
	}, steps, nil
}

func (r *resolver) steps(b fileBoard) ([]Step, error) {
	steps := make([]Step, 0, len(b.Steps))
	for _, fs := range b.Steps {
		steps = append(steps, Step{
			ID: fs.ID, Title: cmp.Or(strings.TrimSpace(fs.Title), fs.ID), Role: fs.Role, Column: fs.Column, Kind: fs.Kind, Code: fs.Code,
			SameAgentAs: fs.SameAgentAs, Experts: slices.Clone(fs.Experts), Instructions: instructionsOf(&fs.Instructions, ""),
		})
	}
	gated := map[string]bool{}
	for _, fg := range b.Gates {
		i := slices.IndexFunc(steps, func(s Step) bool { return s.ID == fg.Step })
		switch {
		case i < 0:
			return nil, fmt.Errorf("invalid_params: a gate names the step %q the board does not have", fg.Step)
		case gated[fg.Step]:
			return nil, fmt.Errorf("invalid_params: step %s has two gates", fg.Step)
		}
		gated[fg.Step] = true
		gate, err := r.gate(fg)
		if err != nil {
			return nil, err
		}
		steps[i].Gate = gate
	}
	return steps, nil
}

func (r *resolver) gate(fg fileGate) (*Gate, error) {
	decider := r.address(fg.Decider)
	if decider == "" && isPerson(Address(fg.Decider)) {
		decider = userLocal
	}
	g := &Gate{Decider: decider, When: slices.Clone(fg.When), Final: fg.Final, Committee: fg.Committee.clone()}
	if fg.Fallback == nil {
		return g, nil
	}
	after, err := time.ParseDuration(fg.Fallback.After)
	if err != nil {
		return nil, fmt.Errorf("invalid_params: step %s: fallback after: %w", fg.Step, err)
	}
	to := r.address(fg.Fallback.To)
	if to == "" && fg.Fallback.To != "" {
		return g, nil
	}
	g.Fallback = &Fallback{After: after, To: to}
	return g, nil
}

func (r *resolver) address(s string) Address {
	switch s {
	case "":
		return ""
	case addrUserShort:
		return userLocal
	}
	if isPerson(Address(s)) {
		return r.person(Address(s))
	}
	kind, name, _ := strings.Cut(s, ":")
	if kind != addrAgent {
		return Address(s)
	}
	if id, ok := r.agent(name); ok {
		return agentAddress(id)
	}
	return ""
}

// person leaves out who can't act on the board: a file of another workspace names people that are not here.
func (r *resolver) person(addr Address) Address {
	if actsOn(memberAt(r.people, addr), r.board) {
		return addr
	}
	if !slices.Contains(r.unknown, string(addr)) {
		r.unknown = append(r.unknown, string(addr))
	}
	return ""
}

func (b fileBoard) people() []Address {
	var out []Address
	add := func(s string) {
		if isPerson(Address(s)) {
			out = append(out, Address(s))
		}
	}
	for _, r := range b.Roles {
		add(r.Filler)
	}
	for _, g := range b.Gates {
		add(g.Decider)
		if g.Fallback != nil {
			add(g.Fallback.To)
		}
	}
	return out
}

func (r *resolver) agents(names *[]string) *[]string {
	if names == nil {
		return nil
	}
	ids := make([]string, 0, len(*names))
	for _, name := range *names {
		if id, ok := r.agent(name); ok && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return &ids
}

func (r *resolver) agent(name string) (string, bool) {
	id, ok := agentByName(r.refs, name)
	if !ok && !slices.Contains(r.unknown, name) {
		r.unknown = append(r.unknown, name)
	}
	return id, ok
}

func (a *app) importDraft(ctx context.Context, cmd pluginsdk.CommandRun, args boardWriteArgs, steps []Step, title string, unknown []string) (made Board, asked any, err error) {
	b := blankBoard()
	b.Template = templateImported
	b.Title = cmp.Or(strings.TrimSpace(title), importedTitle)
	if len([]rune(b.Title)) > maxTitle {
		return Board{}, nil, errTitleLong
	}
	args.apply(&b, steps)
	if err := checkBoard(b); err != nil {
		return Board{}, nil, err
	}
	if args.Ends != nil {
		if err := args.proposeEnds(&b, a.now()); err != nil {
			return Board{}, nil, err
		}
	}
	return a.createBoard(ctx, cmd, b, unknown)
}

func (a *app) importBytes(ctx context.Context, ws string, args importArgs, user bool) ([]byte, error) {
	if args.JSON != "" {
		if len(args.JSON) > maxImportBytes {
			return nil, errImportTooBig
		}
		return []byte(args.JSON), nil
	}
	path, err := a.readablePath(ctx, ws, args.Path, !user)
	if err != nil {
		return nil, err
	}
	return readRegular(path)
}

func parseBoardFile(raw []byte) (boardFile, error) {
	var file boardFile
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return boardFile{}, fmt.Errorf("invalid_params: %w", err)
	}
	if dec.More() {
		return boardFile{}, errors.New("invalid_params: the file holds more than one JSON value")
	}
	if file.Factory != fileVersion {
		return boardFile{}, errImportVersion
	}
	return file, nil
}

func (a *app) writablePath(ctx context.Context, ws, path string) (string, error) {
	if filepath.Ext(path) != exportExtension {
		return "", errExportName
	}
	target, err := a.confinedPath(ctx, ws, path)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(target)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return target, nil
	case err != nil:
		return "", err
	case !info.Mode().IsRegular():
		return "", errNotRegular
	case !isBoardFile(target, info.Size()):
		return "", errNotExport
	}
	return target, nil
}

func isBoardFile(path string, size int64) bool {
	if size > maxImportBytes {
		return false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var probe struct {
		Factory int `json:"factory"`
	}
	return json.Unmarshal(raw, &probe) == nil && probe.Factory != 0
}

func (a *app) readablePath(ctx context.Context, ws, path string, confine bool) (string, error) {
	if !confine {
		return a.absolutePath(ctx, ws, path)
	}
	target, err := a.confinedPath(ctx, ws, path)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(target)
	switch {
	case err != nil:
		return "", err
	case !info.Mode().IsRegular():
		return "", errNotRegular
	}
	return target, nil
}

func (a *app) absolutePath(ctx context.Context, ws, path string) (string, error) {
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	folders := a.folders(ctx, ws)
	if len(folders) == 0 {
		return "", errNoFolder
	}
	return filepath.Join(folders[0], path), nil
}

func (a *app) confinedPath(ctx context.Context, ws, path string) (string, error) {
	path, err := a.absolutePath(ctx, ws, path)
	if err != nil {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", fmt.Errorf("invalid_params: %w", err)
	}
	target := filepath.Join(dir, filepath.Base(path))
	for _, folder := range a.folders(ctx, ws) {
		root, err := filepath.EvalSymlinks(folder)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(root, target)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return target, nil
		}
	}
	return "", errOutsideFolders
}

func readRegular(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("invalid_params: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotRegular
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxImportBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxImportBytes {
		return nil, errImportTooBig
	}
	return raw, nil
}

func agentName(refs []Agent, id string) (string, bool) {
	i := slices.IndexFunc(refs, func(r Agent) bool { return r.ID == id })
	if i < 0 {
		return "", false
	}
	return refs[i].Name, true
}

func agentByName(refs []Agent, name string) (string, bool) {
	i := slices.IndexFunc(refs, func(r Agent) bool { return strings.EqualFold(r.Name, name) })
	if i < 0 {
		return "", false
	}
	return refs[i].ID, true
}

func hostFolders(h *pluginsdk.Host) func(context.Context, string) []string {
	return func(ctx context.Context, ws string) []string {
		w, err := h.GetWorkspace(ctx, ws)
		if err != nil {
			return nil
		}
		paths := make([]string, 0, len(w.Folders))
		for _, f := range w.Folders {
			paths = append(paths, f.Path)
		}
		return paths
	}
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
