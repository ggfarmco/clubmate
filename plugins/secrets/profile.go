package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const (
	profilePrefix = "profile/"

	defaultProfile = "dev"
	maxEnvFile     = 1 << 20
	maxEnvLines    = 500
	maxNameTries   = 100
	repoWait       = 5 * time.Second
	ignoreFile     = ".gitignore"
)

var (
	profilePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)
	servedPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	notInNames     = regexp.MustCompile(`[^A-Z0-9_]+`)

	errProfileName    = errors.New("profile: use letters, digits, - and _, at most 32, for example dev")
	errServed         = errors.New("file: use the name of a file with no folder, for example .env")
	errNoLines        = errors.New("no NAME=value lines in this file")
	errPickLine       = errors.New("tick at least one line")
	errFileChanged    = errors.New("the file changed since it was read. Look at the lines again")
	errRepo           = errors.New("Clubmate could not read which repo this folder belongs to, try again")
	errProfileChanged = errors.New("the profile changed, run it again")
	errOneOf          = errors.New("name secrets or a profile, not both")
)

type ProfileVar struct {
	Env    string `json:"env"`
	Secret string `json:"secret"`
}

type Profile struct {
	Repo string       `json:"repo"`
	Name string       `json:"name"`
	File string       `json:"file"`
	Vars []ProfileVar `json:"vars"`
	At   time.Time    `json:"at"`
}

type envFile struct {
	path  string
	real  string
	mode  os.FileMode
	sum   [sha256.Size]byte
	raw   []byte
	lines []envLine
}

type importArgs struct {
	Path      string   `json:"path"`
	Lines     []string `json:"lines"`
	Profile   string   `json:"profile"`
	File      string   `json:"file"`
	NoMask    []string `json:"noMask"`
	Policy    string   `json:"policy"`
	KeepFile  bool     `json:"keepFile"`
	Gitignore bool     `json:"gitignore"`
}

type stays struct {
	Name string `json:"name"`
	Why  string `json:"why,omitempty"`
}

type importReply struct {
	Profile string       `json:"profile"`
	Repo    string       `json:"repo"`
	File    string       `json:"file"`
	Vars    []ProfileVar `json:"vars"`
	Stays   []stays      `json:"stays,omitempty"`
	Deleted bool         `json:"deleted,omitempty"`
	Note    string       `json:"note,omitempty"`
}

type plannedVar struct {
	ProfileVar
	line   envLine
	stored bool
}

type takenError struct {
	repo string
	name string
}

func (pf Profile) key() string { return profilePrefix + pf.Repo + "/" + pf.Name }

func (pf Profile) label() string { return filepath.Base(pf.Repo) + " · " + pf.Name }

func (pf Profile) names() []string {
	out := make([]string, 0, len(pf.Vars))
	for _, v := range pf.Vars {
		out = append(out, v.Secret)
	}
	return out
}

func (p *plugin) importEnvCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var in importArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	f, err := readEnvFile(in.Path)
	if err != nil {
		return nil, err
	}
	return p.importEnv(ctx, f, in)
}

func readEnvFile(path string) (*envFile, error) {
	path, err := homePath(path)
	if err != nil {
		return nil, err
	}
	missing := fmt.Errorf("no file at %s", clipLine(path, maxLine))
	if !filepath.IsAbs(path) {
		return nil, missing
	}
	f := &envFile{path: filepath.Clean(path)}
	if f.real, err = filepath.EvalSymlinks(f.path); err != nil {
		return nil, missing
	}
	if f.raw, f.mode, err = readWhole(f.real); err != nil {
		return nil, cmpError(err, missing)
	}
	f.sum = sha256.Sum256(f.raw)
	f.lines = parseDotenv(f.raw)
	switch n := len(f.lines); {
	case n == 0:
		return nil, errNoLines
	case n > maxEnvLines:
		return nil, fmt.Errorf("the file has %d values, the limit is %d", n, maxEnvLines)
	}
	return f, nil
}

func cmpError(err, missing error) error {
	if errors.Is(err, os.ErrNotExist) {
		return missing
	}
	return err
}

func readWhole(path string) ([]byte, os.FileMode, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, os.ErrNotExist
	}
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, 0, errors.New("the file cannot be read")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxEnvFile+1))
	switch {
	case err != nil:
		return nil, 0, errors.New("the file cannot be read")
	case len(raw) > maxEnvFile:
		return nil, 0, fmt.Errorf("the file is larger than %d KiB", maxEnvFile>>10)
	}
	return raw, info.Mode().Perm(), nil
}

func (f *envFile) unchanged() bool {
	real, err := filepath.EvalSymlinks(f.path)
	if err != nil || real != f.real {
		return false
	}
	raw, _, err := readWhole(f.real)
	return err == nil && sha256.Sum256(raw) == f.sum
}

func (f *envFile) line(name string) (envLine, bool) {
	i := slices.IndexFunc(f.lines, func(l envLine) bool { return l.Name == name })
	if i < 0 {
		return envLine{}, false
	}
	return f.lines[i], true
}

func (p *plugin) importEnv(ctx context.Context, f *envFile, in importArgs) (importReply, error) {
	pf, picked, err := p.newProfile(ctx, f, &in)
	if err != nil {
		return importReply{}, err
	}
	defer p.lockName(pf.key())()
	if _, taken := p.profile(pf.Repo, pf.Name); taken {
		return importReply{}, takenError{repo: pf.Repo, name: pf.Name}
	}
	vars, err := p.planVars(ctx, picked, pf.Name, in)
	if err != nil {
		return importReply{}, err
	}
	for _, v := range vars {
		if err := p.keepVar(ctx, v, in); err != nil {
			return importReply{}, err
		}
		pf.Vars = append(pf.Vars, v.ProfileVar)
	}
	if !f.unchanged() {
		return importReply{}, errFileChanged
	}
	if err := p.storeProfile(ctx, pf); err != nil {
		return importReply{}, err
	}
	reply := importReply{Profile: pf.Name, Repo: pf.Repo, File: pf.File, Vars: pf.Vars}
	taken := map[string]bool{}
	if !in.KeepFile {
		for _, name := range in.Lines {
			taken[name] = true
		}
		if reply.Deleted, err = f.takeOut(taken); err != nil {
			return importReply{}, errors.Join(err, p.dropProfile(context.WithoutCancel(ctx), pf))
		}
	}
	for _, l := range f.lines {
		if !taken[l.Name] || l.Why != "" {
			reply.Stays = append(reply.Stays, stays{Name: l.Name, Why: l.Why})
		}
	}
	if in.Gitignore {
		if err := ignore(ctx, f.path); err != nil {
			reply.Note = filepath.Base(f.path) + " was not added to .gitignore: " + err.Error()
		}
	}
	return reply, nil
}

func (e takenError) Error() string {
	return filepath.Base(e.repo) + " has a profile " + e.name + ". Pick another name"
}

func (p *plugin) newProfile(ctx context.Context, f *envFile, in *importArgs) (Profile, []envLine, error) {
	pf := Profile{Name: in.Profile, File: in.File, At: p.now()}
	if pf.Name == "" {
		pf.Name = defaultProfile
	}
	if pf.File == "" {
		pf.File = filepath.Base(f.path)
	}
	if !profilePattern.MatchString(pf.Name) {
		return pf, nil, errProfileName
	}
	if !servedPattern.MatchString(pf.File) || strings.Trim(pf.File, ".") == "" {
		return pf, nil, errServed
	}
	if in.Policy != "" && policyWords[in.Policy] == "" {
		return pf, nil, errPolicy
	}
	in.Lines = cleanList(in.Lines)
	if len(in.Lines) == 0 {
		return pf, nil, errPickLine
	}
	picked := make([]envLine, 0, len(in.Lines))
	for _, name := range in.Lines {
		l, ok := f.line(name)
		switch {
		case !ok:
			return pf, nil, fmt.Errorf("lines: the file has no line %s", clipLine(name, maxNameShown))
		case l.Why != "":
			return pf, nil, fmt.Errorf("lines: %s stays in the file: %s", l.Name, l.Why)
		}
		picked = append(picked, l)
	}
	repo, err := repoOf(ctx, filepath.Dir(f.path))
	pf.Repo = repo
	return pf, picked, err
}

func repoOf(ctx context.Context, dir string) (string, error) {
	dir = gitrepo.Canonical(dir)
	root, ok := gitrepo.RepoRoot(dir)
	if !ok {
		return dir, nil
	}
	ctx, cancel := context.WithTimeout(ctx, repoWait)
	defer cancel()
	_, common, err := gitrepo.Dirs(ctx, root)
	if err != nil {
		logError("read the repo of a folder", err)
		return "", errRepo
	}
	if filepath.Base(common) == ".git" {
		return filepath.Dir(common), nil
	}
	return common, nil
}

func (p *plugin) planVars(ctx context.Context, picked []envLine, profile string, in importArgs) ([]plannedVar, error) {
	used := map[string]bool{}
	out := make([]plannedVar, 0, len(picked))
	for _, l := range picked {
		v, err := p.planVar(ctx, l, profile, in, used)
		if err != nil {
			return nil, err
		}
		used[v.Secret] = true
		out = append(out, v)
	}
	return out, nil
}

func (p *plugin) planVar(ctx context.Context, l envLine, profile string, in importArgs, used map[string]bool) (plannedVar, error) {
	for i := range maxNameTries {
		name := importName(l.Name, profile, i)
		if used[name] {
			continue
		}
		v := plannedVar{ProfileVar: ProfileVar{Env: l.Name, Secret: name}, line: l}
		s, taken, err := p.secret(ctx, name)
		if err != nil || !taken {
			return v, err
		}
		if s.Kind != kindEnv || s.Env != l.Name || len(s.Scope)+len(s.Programs) > 0 || s.Policy != cmp.Or(in.Policy, policySession) || s.NoMask != slices.Contains(in.NoMask, l.Name) {
			continue
		}
		value, err := p.readValue(ctx, s)
		if err != nil {
			return v, err
		}
		if string(value) == l.Value {
			v.stored = true
			return v, nil
		}
	}
	return plannedVar{}, fmt.Errorf("no free name for %s", l.Name)
}

func importName(env, profile string, try int) string {
	name := strings.TrimLeft(strings.ToUpper(env), "_")
	if !namePattern.MatchString(name) {
		name = "ENV_" + name
	}
	end := ""
	if try > 0 {
		end = "_" + notInNames.ReplaceAllString(strings.ToUpper(profile), "_")
	}
	if try > 1 {
		end += "_" + strconv.Itoa(try)
	}
	return name[:min(len(name), 64-len(end))] + end
}

func (p *plugin) keepVar(ctx context.Context, v plannedVar, in importArgs) error {
	if v.stored {
		return nil
	}
	plain := slices.Contains(in.NoMask, v.Env)
	set := setInput{Name: v.Secret, Kind: kindEnv, Value: &v.line.Value, Env: &v.Env, Policy: in.Policy, NoMask: &plain, AllWorkspaces: true, create: true}
	if _, err := p.set(ctx, set); err != nil {
		logError("import "+v.Env, err)
		return fmt.Errorf("the Keychain did not save %s. The .env file is unchanged and no profile was made. Import again to go on", v.Env)
	}
	s, _, err := p.secret(ctx, v.Secret)
	var value []byte
	if err == nil {
		value, err = p.loadParts(ctx, s)
	}
	if err == nil && string(value) == v.line.Value {
		return nil
	}
	_, err = p.remove(context.WithoutCancel(ctx), v.Secret)
	logError("remove "+v.Secret, err)
	return fmt.Errorf("the Keychain gave back another value for %s. The .env file is unchanged and no profile was made. Import again to go on", v.Env)
}

func (f *envFile) takeOut(taken map[string]bool) (deleted bool, err error) {
	left := dropLines(f.raw, f.lines, taken)
	failed := errors.New("the file could not be changed. It is as it was, and no profile was made. Import again to go on")
	tmp, err := os.CreateTemp(filepath.Dir(f.real), ".clubmate-env-")
	if err != nil {
		return false, failed
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(left)
	err = errors.Join(err, tmp.Chmod(f.mode), tmp.Sync(), tmp.Close())
	if err != nil {
		return false, failed
	}
	if !f.unchanged() {
		return false, errFileChanged
	}
	if len(bytes.TrimSpace(bytes.TrimPrefix(left, bom))) == 0 {
		if os.Remove(f.real) != nil {
			return false, failed
		}
		if f.path != f.real {
			logError("remove the link to an empty file", os.Remove(f.path))
		}
		return true, nil
	}
	if os.Rename(tmp.Name(), f.real) != nil {
		return false, failed
	}
	return false, nil
}

func ignored(ctx context.Context, path string) bool {
	ctx, cancel := context.WithTimeout(ctx, repoWait)
	defer cancel()
	root, ok := gitrepo.RepoRoot(filepath.Dir(path))
	if !ok {
		return true
	}
	_, err := gitrepo.Run(ctx, root, "check-ignore", "-q", "--", path)
	return err == nil
}

func ignore(ctx context.Context, path string) error {
	if ignored(ctx, path) {
		return nil
	}
	root, ok := gitrepo.RepoRoot(filepath.Dir(path))
	if !ok {
		return nil
	}
	at := filepath.Join(root, ignoreFile)
	raw, err := os.ReadFile(at)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("it cannot be read")
	}
	line := filepath.Base(path) + "\n"
	if len(raw) > 0 && !bytes.HasSuffix(raw, []byte("\n")) {
		line = "\n" + line
	}
	file, err := os.OpenFile(at, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return errors.New("it cannot be written")
	}
	_, err = file.WriteString(line)
	if errors.Join(err, file.Close()) != nil {
		return errors.New("it cannot be written")
	}
	return nil
}

func (p *plugin) storeProfile(ctx context.Context, pf Profile) error {
	if err := p.h.StorageSet(ctx, pf.key(), pf); err != nil {
		return fmt.Errorf("store the profile: %w", err)
	}
	p.mu.Lock()
	p.profiles[pf.key()] = pf
	p.mu.Unlock()
	p.redraw()
	return nil
}

func (p *plugin) dropProfile(ctx context.Context, pf Profile) error {
	if err := p.h.StorageDelete(ctx, pf.key()); err != nil {
		return fmt.Errorf("delete the profile: %w", err)
	}
	p.mu.Lock()
	delete(p.profiles, pf.key())
	p.mu.Unlock()
	p.redraw()
	return nil
}

func (p *plugin) loadProfiles(ctx context.Context) error {
	return loadEach(ctx, p.h, profilePrefix, func(key string, pf Profile) { p.profiles[key] = pf })
}

func (p *plugin) allProfiles() []Profile {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.SortedFunc(maps.Values(p.profiles), func(a, b Profile) int { return strings.Compare(a.label()+a.Repo, b.label()+b.Repo) })
}

func (p *plugin) profile(repo, name string) (Profile, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pf, ok := p.profiles[Profile{Repo: repo, Name: name}.key()]
	return pf, ok
}

func (p *plugin) profileAt(ctx context.Context, cwd, name string) (Profile, error) {
	repo, err := repoOf(ctx, cwd)
	if err != nil {
		return Profile{}, err
	}
	if pf, ok := p.profile(repo, name); ok {
		return pf, nil
	}
	var have []string
	for _, pf := range p.allProfiles() {
		if pf.Repo == repo {
			have = append(have, pf.Name)
		}
	}
	at := clipLine(filepath.Base(repo), maxNameShown)
	if len(have) == 0 {
		return Profile{}, fmt.Errorf("%s has no profiles: the user makes one from a .env file in Settings › Secrets", at)
	}
	return Profile{}, fmt.Errorf("%s has no profile %s, it has: %s", at, clipLine(name, maxNameShown), strings.Join(have, ", "))
}

func (p *plugin) profileSecrets(pf Profile) ([]Secret, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Secret, 0, len(pf.Vars))
	for _, v := range pf.Vars {
		s, ok := p.secrets[v.Secret]
		if !ok || s.Kind != kindEnv {
			return nil, fmt.Errorf("the profile %s needs the env value %s, which is gone", pf.Name, v.Secret)
		}
		s.Env = v.Env
		out = append(out, s)
	}
	return out, nil
}
