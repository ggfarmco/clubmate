package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/secrets/sign"
)

const (
	secretPrefix  = "secret/"
	pendingPrefix = "pending/"

	kindHTTP      = "http"
	kindEnv       = "env"
	kindSSH       = "ssh"
	kindFile      = "file"
	kindSigner    = "signer"
	kindReference = "reference"

	policyAuto    = "auto"
	policySession = "session"
	policyEach    = "each"

	maxValue     = 64 << 10
	shortValue   = 8
	maxNote      = 1000
	partSize     = 2400
	valueTimeout = 45 * time.Second
)

var (
	namePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)
	envPattern  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

	systemEnv = []string{"PATH", "HOME", "SHELL", "USER", "LOGNAME", "TMPDIR", "PWD", "LANG", "TERM", "ZDOTDIR", "SSH_AUTH_SOCK"}

	errName        = errors.New("name: use upper case letters, digits and _, 2 to 64 characters, for example GH_TOKEN")
	errScope       = errors.New("say where the secret works: allWorkspaces true, or scope with at least one workspace id")
	errNeedValue   = errors.New("value is required")
	errTwoValues   = errors.New("give value or valueBytes, not both")
	errNotText     = errors.New("the value is not text: only a secret of the kind file keeps binary data; nothing was changed")
	errKindChange  = errors.New("the kind of a secret does not change: add a new secret")
	errTarget      = errors.New("target is required: the name that macOS has")
	errNoTargetArg = errors.New("target is only for the kind reference")
	errSSHFields   = errors.New("an ssh key has no env, programs, target or mask setting")
	errFileFields  = errors.New("a file has no programs, hosts, target or mask setting")
	errHostsField  = errors.New("hosts is only for the kind ssh")
	errReference   = errors.New("a reference has no value, env, programs, hosts or policy")
	errHookField   = errors.New("hookMayAllow is not for a signing key or a reference: a hook never widens signer rules")
	errNote        = fmt.Errorf("note: use at most %d characters", maxNote)
	errPolicy      = errors.New("policy: use auto, session or each")
	errNUL         = errors.New("the value holds a NUL byte, which no environment can carry")
)

type Secret struct {
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Note     string    `json:"note,omitempty"`
	Policy   string    `json:"policy"`
	Scope    []string  `json:"scope,omitempty"`
	Env      string    `json:"env,omitempty"`
	Programs []string  `json:"programs,omitempty"`
	Hosts    []string  `json:"hosts,omitempty"`
	Target   string    `json:"target,omitempty"`
	File     string    `json:"file,omitempty"`
	HTTP     *HTTPRule `json:"http,omitempty"`
	NoMask   bool      `json:"noMask,omitempty"`

	HookMayAllow bool `json:"hookMayAllow,omitempty"`

	Algorithm string `json:"algorithm,omitempty"`
	Public    string `json:"publicKey,omitempty"`
	Address   string `json:"address,omitempty"`
	Rules     *Rules `json:"rules,omitempty"`

	Short   bool      `json:"short"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	ValueAt time.Time `json:"valueAt,omitzero"`

	Gen   int64 `json:"gen,omitempty"`
	Parts int   `json:"parts,omitempty"`
}

type generation struct {
	Gen   int64 `json:"gen"`
	Parts int   `json:"parts"`
	Key   bool  `json:"key,omitempty"`
}

type setInput struct {
	Name          string    `json:"name"`
	Kind          string    `json:"kind"`
	Value         *string   `json:"value"`
	ValueBytes    []byte    `json:"valueBytes"`
	Note          *string   `json:"note"`
	Policy        string    `json:"policy"`
	Scope         *[]string `json:"scope"`
	AllWorkspaces bool      `json:"allWorkspaces"`
	Env           *string   `json:"env"`
	Programs      *[]string `json:"programs"`
	Hosts         *[]string `json:"hosts"`
	Target        *string   `json:"target"`
	NoMask        *bool     `json:"noMask"`
	HookMayAllow  *bool     `json:"hookMayAllow"`
	Base          *string   `json:"base"`
	Header        *string   `json:"header"`
	Template      *string   `json:"template"`
	Query         *string   `json:"query"`
	Methods       *[]string `json:"methods"`
	Paths         *[]string `json:"paths"`
	Algorithm     string    `json:"algorithm"`
	From          string    `json:"from"`
	Passphrase    string    `json:"passphrase"`
	Path          string    `json:"path"`

	create bool
	file   string
	seen   string
}

type nameArgs struct {
	Name string `json:"name"`
}

type listed struct {
	Secret
	Gen   int    `json:"gen,omitempty"`
	Parts int    `json:"parts,omitempty"`
	Proxy string `json:"proxy,omitempty"`
}

type setReply struct {
	Name    string `json:"name"`
	Created bool   `json:"created"`
	Short   bool   `json:"short"`
}

type deleteReply struct {
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
}

func (s Secret) masked() bool {
	return s.Kind != kindReference && s.Kind != kindSigner && !s.NoMask && !s.Short
}

func (s Secret) generation() generation {
	return generation{Gen: s.Gen, Parts: s.Parts, Key: s.Kind == kindSigner}
}

func (s Secret) inWorkspace(workspace string) bool {
	return len(s.Scope) == 0 || slices.Contains(s.Scope, workspace)
}

func (p *plugin) secret(_ context.Context, name string) (Secret, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.secrets[name]
	return s, ok, nil
}

func (p *plugin) all() []Secret {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.SortedFunc(maps.Values(p.secrets), func(a, b Secret) int { return cmp.Compare(a.Name, b.Name) })
}

func (p *plugin) listCmd(_ context.Context, cmd pluginsdk.CommandRun) (any, error) {
	out := []listed{}
	for _, s := range p.all() {
		if isUser(cmd) || s.inWorkspace(cmd.WorkspaceID) {
			row := listed{Secret: s}
			switch {
			case s.Kind == kindHTTP:
				row.Proxy = proxyForm(s.Name)
			case s.Algorithm == sign.Secp256k1:
				row.Proxy = signForm(s.Name)
			}
			out = append(out, row)
		}
	}
	return out, nil
}

func (p *plugin) setCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var in setInput
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	return p.set(ctx, in)
}

func (p *plugin) deleteCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var in nameArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	return p.remove(ctx, in.Name)
}

func (p *plugin) set(ctx context.Context, in setInput) (setReply, error) {
	if !namePattern.MatchString(in.Name) {
		return setReply{}, errName
	}
	defer p.lockName(in.Name)()
	old, exists, err := p.secret(ctx, in.Name)
	if err != nil {
		return setReply{}, err
	}
	if err := p.checkMutation(ctx, old); err != nil {
		return setReply{}, err
	}
	if exists && in.create {
		return setReply{}, errExists
	}
	if in.seen != "" {
		if err := old.unchanged(exists, in.seen); err != nil {
			return setReply{}, err
		}
	}
	if err := in.readBytes(cmp.Or(old.Kind, in.Kind)); err != nil {
		return setReply{}, err
	}
	next, err := in.merge(old, exists)
	if err != nil {
		return setReply{}, err
	}
	if err := p.checkScope(ctx, old.Scope, next.Scope); err != nil {
		return setReply{}, err
	}
	value := in.Value
	if next.Kind == kindSigner && !exists {
		key, err := in.key()
		if err != nil {
			return setReply{}, err
		}
		next.useKey(key)
		value = new(string(sign.Marshal(key)))
	}
	next.Updated = p.now()
	if !exists {
		next.Created = next.Updated
		p.dropUses(ctx, next.Name)
	}
	if value == nil {
		err = p.storeMeta(ctx, next)
	} else {
		next.Short, next.ValueAt = len(*value) < shortValue, next.Updated
		err = p.saveValue(ctx, next, []byte(*value))
	}
	if err != nil {
		return setReply{}, err
	}
	if exists {
		p.auditChange(ctx, next.Name, next.Scope, decisionChanged, changes(old, next, in.Value != nil))
	} else {
		p.auditChange(ctx, next.Name, next.Scope, decisionAdded, "")
	}
	p.publishChanged(ctx)
	return setReply{Name: next.Name, Created: !exists, Short: next.Short}, nil
}

func (s Secret) unchanged(exists bool, seen string) error {
	switch {
	case !exists:
		return pluginsdk.ErrGone
	case s.seen() != seen:
		return errStale
	}
	return nil
}

func changes(old, next Secret, replaced bool) string {
	var out []string
	if replaced {
		out = append(out, "value replaced")
	}
	if old.Policy != next.Policy {
		out = append(out, "policy: "+policyChange[old.Policy]+" → "+policyChange[next.Policy])
	}
	for _, f := range []struct {
		what    string
		changed bool
	}{
		{"scope", !slices.Equal(old.Scope, next.Scope)},
		{"env name", old.Env != next.Env},
		{"programs", !slices.Equal(old.Programs, next.Programs)},
		{"hosts", !slices.Equal(old.Hosts, next.Hosts)},
		{"request rules", !reflect.DeepEqual(old.HTTP, next.HTTP)},
		{"target", old.Target != next.Target},
		{"mask", old.NoMask != next.NoMask},
		{"hook may allow", old.HookMayAllow != next.HookMayAllow},
		{"note", old.Note != next.Note},
	} {
		if f.changed {
			out = append(out, f.what)
		}
	}
	return strings.Join(out, ", ")
}

// readBytes makes the value from raw bytes: a file keeps each one, a text loses the line end that a shell adds.
func (in *setInput) readBytes(kind string) error {
	switch {
	case in.ValueBytes == nil:
		return nil
	case in.Value != nil:
		return errTwoValues
	}
	v := string(in.ValueBytes)
	if kind != kindFile {
		if v = strings.TrimSuffix(v, "\n"); !utf8.ValidString(v) {
			return errNotText
		}
	}
	in.Value = &v
	return nil
}

func (in setInput) merge(old Secret, exists bool) (Secret, error) {
	s := old
	if !exists {
		s = Secret{Name: in.Name, Kind: in.Kind, Env: in.Name, Policy: policySession}
		switch in.Kind {
		case kindSSH, kindHTTP:
			s.Env = ""
		case kindReference:
			s.Env, s.Policy = "", policyAuto
		case kindSigner:
			s.Env, s.Policy = "", ""
		}
	}
	if in.Kind != "" && in.Kind != s.Kind {
		return Secret{}, errKindChange
	}
	if in.Note != nil {
		s.Note = strings.TrimSpace(*in.Note)
	}
	if len([]rune(s.Note)) > maxNote {
		return Secret{}, errNote
	}
	if err := in.mergeScope(&s, exists); err != nil {
		return Secret{}, err
	}
	if in.HookMayAllow != nil {
		s.HookMayAllow = *in.HookMayAllow
	}
	if s.HookMayAllow && (s.Kind == kindSigner || s.Kind == kindReference) {
		return Secret{}, errHookField
	}
	if in.hasRule() && s.Kind != kindHTTP {
		return Secret{}, errHTTPField
	}
	if s.Kind != kindSigner && in.makesKey() {
		return Secret{}, errSignerArgs
	}
	merge, ok := map[string]func(*Secret, bool) error{kindHTTP: in.mergeHTTP, kindEnv: in.mergeEnv, kindSSH: in.mergeSSH, kindFile: in.mergeFile, kindSigner: in.mergeSigner, kindReference: in.mergeReference}[s.Kind]
	if !ok || !slices.Contains(kindOrder, s.Kind) {
		return Secret{}, errKind(s.Kind)
	}
	if err := merge(&s, exists); err != nil {
		return Secret{}, err
	}
	return s, nil
}

func (in setInput) mergeScope(s *Secret, exists bool) error {
	switch {
	case in.AllWorkspaces && in.Scope != nil && len(*in.Scope) > 0:
		return errScope
	case in.AllWorkspaces:
		s.Scope = nil
	case in.Scope != nil && len(*in.Scope) > 0:
		s.Scope = slices.Compact(slices.Sorted(slices.Values(*in.Scope)))
	case in.Scope != nil || !exists:
		return errScope
	}
	return nil
}

func (in setInput) mergeHTTP(s *Secret, exists bool) error {
	if in.Programs != nil && len(*in.Programs) > 0 || in.Hosts != nil && len(*in.Hosts) > 0 || in.Target != nil && *in.Target != "" || in.NoMask != nil && *in.NoMask {
		return errHTTPFields
	}
	if err := errors.Join(in.mergePolicy(s), in.needsValue(exists)); err != nil {
		return err
	}
	if in.Env != nil {
		s.Env = strings.TrimSpace(*in.Env)
	}
	if s.Env != "" {
		if err := checkEnvName(s.Env); err != nil {
			return err
		}
	}
	rule, err := in.mergeRule(s.HTTP).clean()
	if err != nil {
		return err
	}
	s.HTTP = &rule
	if in.Value == nil {
		return nil
	}
	return checkAPIValue(*in.Value)
}

func (in setInput) hasRule() bool {
	return in.Base != nil || in.Header != nil || in.Template != nil || in.Query != nil || in.Methods != nil || in.Paths != nil
}

func (in setInput) mergeRule(old *HTTPRule) HTTPRule {
	var r HTTPRule
	if old != nil {
		r = *old
	}
	if in.Header != nil || in.Template != nil || in.Query != nil {
		r.Header, r.Template, r.Query = given(in.Header, ""), given(in.Template, ""), given(in.Query, "")
	}
	r.Base = given(in.Base, r.Base)
	r.Methods, r.Paths = given(in.Methods, r.Methods), given(in.Paths, r.Paths)
	return r
}

func given[T any](v *T, old T) T {
	if v == nil {
		return old
	}
	return *v
}

func (in *setInput) useRule(r HTTPRule) {
	in.Base, in.Header, in.Template, in.Query, in.Methods, in.Paths = &r.Base, &r.Header, &r.Template, &r.Query, &r.Methods, &r.Paths
}

func (in setInput) mergeEnv(s *Secret, exists bool) error {
	if in.Target != nil && *in.Target != "" {
		return errNoTargetArg
	}
	if in.Hosts != nil && len(*in.Hosts) > 0 {
		return errHostsField
	}
	if err := errors.Join(in.mergePolicy(s), in.mergeEnvName(s)); err != nil {
		return err
	}
	if in.Programs != nil {
		s.Programs = cleanList(*in.Programs)
	}
	if in.NoMask != nil {
		s.NoMask = *in.NoMask
	}
	if err := in.needsValue(exists); err != nil || in.Value == nil {
		return err
	}
	return checkValue(*in.Value)
}

func (in setInput) mergeSSH(s *Secret, exists bool) error {
	if in.Env != nil && *in.Env != "" || in.Programs != nil && len(*in.Programs) > 0 || in.Target != nil && *in.Target != "" || in.NoMask != nil && *in.NoMask {
		return errSSHFields
	}
	if err := errors.Join(in.mergePolicy(s), in.needsValue(exists)); err != nil {
		return err
	}
	if in.Hosts != nil {
		hosts, err := cleanHosts(*in.Hosts)
		if err != nil {
			return err
		}
		s.Hosts = hosts
	}
	if len(s.Hosts) == 0 {
		return errNoHosts
	}
	if in.Value == nil {
		return nil
	}
	if err := checkSize(*in.Value); err != nil {
		return err
	}
	return checkSSHKey(*in.Value)
}

func (in setInput) mergeFile(s *Secret, exists bool) error {
	if in.Programs != nil && len(*in.Programs) > 0 || in.Hosts != nil && len(*in.Hosts) > 0 || in.Target != nil && *in.Target != "" || in.NoMask != nil && *in.NoMask {
		return errFileFields
	}
	if err := errors.Join(in.mergePolicy(s), in.mergeEnvName(s), in.needsValue(exists)); err != nil || in.Value == nil {
		return err
	}
	if in.ValueBytes == nil {
		s.File = ""
	}
	if name := filepath.Base(in.file); in.file != "" && len(name) <= maxFileName {
		s.File = name
	}
	return checkSize(*in.Value)
}

func (in setInput) mergePolicy(s *Secret) error {
	if in.Policy != "" {
		s.Policy = in.Policy
	}
	if !slices.Contains([]string{policyAuto, policySession, policyEach}, s.Policy) {
		return errPolicy
	}
	return nil
}

func (in setInput) mergeEnvName(s *Secret) error {
	if in.Env != nil {
		s.Env = cmp.Or(strings.TrimSpace(*in.Env), s.Name)
	}
	return checkEnvName(s.Env)
}

func (in setInput) needsValue(exists bool) error {
	if in.Value == nil && !exists {
		return errNeedValue
	}
	return nil
}

func (in setInput) mergeReference(s *Secret, _ bool) error {
	if in.Value != nil || in.Env != nil && *in.Env != "" || in.Programs != nil && len(*in.Programs) > 0 || in.Hosts != nil && len(*in.Hosts) > 0 || in.Policy != "" && in.Policy != policyAuto {
		return errReference
	}
	if in.Target != nil {
		s.Target = strings.TrimSpace(*in.Target)
	}
	if s.Target == "" {
		return errTarget
	}
	return nil
}

func checkEnvName(name string) error {
	if !envPattern.MatchString(name) {
		return fmt.Errorf("env: %q is not a name for an environment variable", name)
	}
	if slices.Contains(systemEnv, name) || strings.HasPrefix(name, "CLUBMATE_") || strings.HasPrefix(name, "DYLD_") {
		return fmt.Errorf("env: %s belongs to the system, use another name", name)
	}
	return nil
}

func checkValue(v string) error {
	if strings.ContainsRune(v, 0) {
		return errNUL
	}
	return checkSize(v)
}

func checkAPIValue(v string) error {
	if strings.ContainsFunc(v, unicode.IsControl) {
		return errAPIValue
	}
	return checkSize(v)
}

func checkSize(v string) error {
	switch {
	case v == "":
		return errNeedValue
	case len(v) > maxValue:
		return fmt.Errorf("the value has %d bytes, the limit is %d", len(v), maxValue)
	}
	return nil
}

func errKind(kind string) error {
	return fmt.Errorf("kind: %q is not one of %s", kind, strings.Join(kindOrder, ", "))
}

func cleanList(in []string) []string {
	var out []string
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func (p *plugin) checkScope(ctx context.Context, old, next []string) error {
	if len(next) == 0 {
		return nil
	}
	list, err := p.h.ListWorkspaces(ctx)
	if err != nil {
		return fmt.Errorf("read the workspaces: %w", err)
	}
	for _, id := range next {
		known := slices.ContainsFunc(list, func(w pluginsdk.Workspace) bool { return w.ID == id })
		if !known && !slices.Contains(old, id) {
			return fmt.Errorf("scope: there is no workspace %q", id)
		}
	}
	return nil
}

// Check before writing pending generations. A later sweep must never remove
// a value whose deletion the broker could not authorize with the service key.
func (p *plugin) checkMutation(ctx context.Context, s Secret) error {
	if missing, ok := p.values.(noStore); ok {
		return missing.err
	}
	if checked, ok := p.values.(interface {
		check(context.Context, Secret) error
	}); ok && s.Gen > 0 {
		return checked.check(ctx, s)
	}
	return nil
}

func (p *plugin) remove(ctx context.Context, name string) (deleteReply, error) {
	if !namePattern.MatchString(name) {
		return deleteReply{}, errName
	}
	defer p.lockName(name)()
	s, ok, err := p.secret(ctx, name)
	if err != nil {
		return deleteReply{}, err
	}
	if !ok {
		return deleteReply{}, fmt.Errorf("there is no secret %s", name)
	}
	if err := p.checkMutation(ctx, s); err != nil {
		return deleteReply{}, err
	}
	if s.Gen > 0 {
		if err := p.addPending(ctx, name, s.generation()); err != nil {
			return deleteReply{}, err
		}
	}
	if err := p.h.StorageDelete(ctx, secretPrefix+name); err != nil {
		p.reload(ctx, name)
		return deleteReply{}, fmt.Errorf("delete %s: %w", name, err)
	}
	p.mu.Lock()
	delete(p.secrets, name)
	p.mu.Unlock()
	p.dropUses(ctx, name)
	p.auditChange(ctx, name, s.Scope, decisionDeleted, "")
	p.publishChanged(ctx)
	reply := deleteReply{Name: name}
	if err := p.sweep(ctx, name); err != nil {
		logError("remove the value of "+name, err)
		reply.Note = "The Keychain did not remove the value. Clubmate tries again when it starts."
	}
	return reply, nil
}

func (p *plugin) loadSecrets(ctx context.Context) error {
	keys, err := p.h.StorageList(ctx, secretPrefix)
	if err != nil {
		return fmt.Errorf("list the secrets: %w", err)
	}
	for _, key := range keys {
		var s Secret
		found, err := p.h.StorageGet(ctx, key, &s)
		if err != nil {
			return fmt.Errorf("read %s: %w", key, err)
		}
		if found {
			p.secrets[s.Name] = s
		}
	}
	return nil
}

func (p *plugin) storeMeta(ctx context.Context, s Secret) error {
	if err := p.h.StorageSet(ctx, secretPrefix+s.Name, s); err != nil {
		p.reload(ctx, s.Name)
		return fmt.Errorf("store %s: %w", s.Name, err)
	}
	p.mu.Lock()
	p.secrets[s.Name] = s
	p.mu.Unlock()
	return nil
}

func (p *plugin) reload(ctx context.Context, name string) {
	var s Secret
	found, err := p.h.StorageGet(context.WithoutCancel(ctx), secretPrefix+name, &s)
	if err != nil {
		logError("read "+name+" again", err)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if found {
		p.secrets[name] = s
		return
	}
	delete(p.secrets, name)
}

func (p *plugin) dropUses(ctx context.Context, name string) {
	p.dropPolicy(ctx, func(k pair) bool { return k.Secret == name })
	p.dropJobUses(ctx, name)
}

func (p *plugin) saveValue(ctx context.Context, s Secret, value []byte) error {
	ctx, cancel := context.WithTimeout(ctx, valueTimeout)
	defer cancel()
	parts := slices.Collect(slices.Chunk([]byte(encodeValue(value)), partSize))
	old := s.generation()
	stale, err := p.pending(ctx, s.Name)
	if err != nil {
		return err
	}
	for _, g := range append(stale, old) {
		s.Gen = max(s.Gen, g.Gen)
	}
	s.Gen, s.Parts = s.Gen+1, len(parts)
	fresh := []generation{s.generation()}
	if old.Gen > 0 {
		fresh = append(fresh, old)
	}
	if err := p.addPending(ctx, s.Name, fresh...); err != nil {
		return err
	}
	err = p.saveParts(ctx, s, parts)
	if err == nil {
		err = p.storeMeta(ctx, s)
	}
	logError("remove the old value of "+s.Name, p.sweep(context.WithoutCancel(ctx), s.Name))
	return err
}

func (p *plugin) saveParts(ctx context.Context, s Secret, parts [][]byte) error {
	for i, part := range parts {
		if err := p.storeOf(s.generation()).save(ctx, itemName(s.Name, s.Gen, i+1), part); err != nil {
			return valueError("the value was not saved, nothing changed", err)
		}
	}
	return nil
}

func (p *plugin) storeOf(g generation) valueStore {
	if g.Key {
		return p.keys
	}
	return p.values
}

func (p *plugin) loadValue(ctx context.Context, s Secret) ([]byte, error) {
	if s.Kind == kindSigner {
		return nil, errSignerValue
	}
	return p.readValue(ctx, s)
}

func (p *plugin) readValue(ctx context.Context, s Secret) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, valueTimeout)
	defer cancel()
	v, err := p.loadParts(ctx, s)
	if err == nil {
		return v, nil
	}
	if now, ok, nowErr := p.secret(ctx, s.Name); nowErr == nil && ok && now.Gen != s.Gen {
		return p.loadParts(ctx, now)
	}
	return nil, err
}

func (p *plugin) loadParts(ctx context.Context, s Secret) ([]byte, error) {
	if s.Gen == 0 {
		return nil, fmt.Errorf("%s has no value", s.Name)
	}
	var text []byte
	for i := range s.Parts {
		part, err := p.storeOf(s.generation()).load(ctx, itemName(s.Name, s.Gen, i+1))
		if err != nil {
			return nil, valueError("the value of "+s.Name+" was not read", err)
		}
		text = append(text, part...)
	}
	v, err := base64.StdEncoding.DecodeString(string(text))
	if err != nil {
		return nil, fmt.Errorf("the value of %s is damaged in the store: replace it", s.Name)
	}
	return v, nil
}

func (p *plugin) pending(ctx context.Context, name string) ([]generation, error) {
	var list []generation
	if _, err := p.h.StorageGet(ctx, pendingPrefix+name, &list); err != nil {
		return nil, fmt.Errorf("read the open saves of %s: %w", name, err)
	}
	return list, nil
}

func (p *plugin) addPending(ctx context.Context, name string, gens ...generation) error {
	list, err := p.pending(ctx, name)
	if err != nil {
		return err
	}
	for _, g := range gens {
		if !slices.Contains(list, g) {
			list = append(list, g)
		}
	}
	if err := p.h.StorageSet(ctx, pendingPrefix+name, list); err != nil {
		return fmt.Errorf("store the open save of %s: %w", name, err)
	}
	return nil
}

func (p *plugin) sweepAll(ctx context.Context) {
	keys, err := p.h.StorageList(ctx, pendingPrefix)
	logError("list the open saves", err)
	for _, key := range keys {
		name := strings.TrimPrefix(key, pendingPrefix)
		unlock := p.lockName(name)
		logError("remove the leftover value of "+name, p.sweep(ctx, name))
		unlock()
	}
}

func (p *plugin) sweep(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, valueTimeout)
	defer cancel()
	list, err := p.pending(ctx, name)
	if err != nil || len(list) == 0 {
		return err
	}
	var kept Secret
	if _, err := p.h.StorageGet(ctx, secretPrefix+name, &kept); err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	var left []generation
	var failed error
	for _, g := range list {
		if g.Gen == kept.Gen {
			continue
		}
		if err := p.removeParts(ctx, name, g); err != nil {
			left, failed = append(left, g), err
		}
	}
	if len(left) > 0 {
		return errors.Join(valueError("an old value stays in the store", failed), p.h.StorageSet(ctx, pendingPrefix+name, left))
	}
	return p.h.StorageDelete(ctx, pendingPrefix+name)
}

func (p *plugin) removeParts(ctx context.Context, name string, g generation) error {
	for i := range g.Parts {
		if err := p.storeOf(g).remove(ctx, itemName(name, g.Gen, i+1)); err != nil {
			return err
		}
	}
	return nil
}

func (p *plugin) lockName(name string) (unlock func()) {
	p.mu.Lock()
	l, ok := p.names[name]
	if !ok {
		l = &sync.Mutex{}
		p.names[name] = l
	}
	p.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func encodeValue(v []byte) string {
	return base64.StdEncoding.EncodeToString(v)
}

func itemName(name string, gen int64, part int) string {
	return fmt.Sprintf("%s@%d#%d", name, gen, part)
}
