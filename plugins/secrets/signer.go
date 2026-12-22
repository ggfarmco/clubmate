package main

import (
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/secrets/sign"
)

const (
	fromNew    = "new"
	fromHex    = "hex"
	fromPEM    = "pem"
	fromPhrase = "phrase"

	approveMethod = "ui.approve"
)

var (
	errSignerFields = errors.New("a signing key has no env, programs, hosts, target, policy or mask setting")
	errSignerArgs   = errors.New("algorithm, from, passphrase and path are only for a new signing key")
	errSignerFixed  = errors.New("a signing key is not replaced: add a new one")
	errSignerValue  = errors.New("a signing key never leaves Clubmate: use secrets_sign")
	errFrom         = errors.New("from: use new, hex, pem or phrase")
	errNewValue     = errors.New("a new key takes no value: use from hex, pem or phrase to import one")
	errNotSigner    = errors.New("this is no signing key")
	errOtherKey     = errors.New("the stored key is not the one that was added, so Clubmate does not sign with it. Delete it and add your key again")

	addressForms = map[string]string{sign.Secp256k1: sign.AddressEVM, sign.Ed25519: sign.AddressSolana}
)

type exportKeyArgs struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type exportKeyReply struct {
	Path string `json:"path"`
}

func (in setInput) mergeSigner(_ *Secret, exists bool) error {
	switch {
	case given(in.Env, "") != "", len(given(in.Programs, nil)) > 0, len(given(in.Hosts, nil)) > 0, given(in.Target, "") != "", in.Policy != "", given(in.NoMask, false):
		return errSignerFields
	case exists && (in.Value != nil || in.makesKey()):
		return errSignerFixed
	}
	return nil
}

func (in setInput) makesKey() bool {
	return in.Algorithm != "" || in.From != "" || in.Passphrase != "" || in.Path != ""
}

func (in setInput) key() (sign.Key, error) {
	alg, value := cmp.Or(in.Algorithm, sign.Secp256k1), given(in.Value, "")
	from := cmp.Or(in.From, fromNew)
	if from != fromPhrase && (in.Passphrase != "" || in.Path != "") {
		return nil, errors.New("passphrase and path are only for from phrase")
	}
	if from != fromNew {
		if err := checkSize(value); err != nil {
			return nil, err
		}
	}
	switch from {
	case fromNew:
		if value != "" {
			return nil, errNewValue
		}
		return sign.Generate(alg)
	case fromHex:
		return sign.ImportHex(alg, value)
	case fromPEM:
		return sign.ImportPEM(alg, value)
	case fromPhrase:
		return sign.FromMnemonic(value, in.Passphrase, cmp.Or(in.Path, sign.DefaultPath(alg)), alg)
	}
	return nil, errFrom
}

func (s *Secret) useKey(k sign.Key) {
	s.Algorithm, s.Public = k.Algorithm(), hex.EncodeToString(k.Public())
	if form := addressForms[s.Algorithm]; form != "" {
		s.Address, _ = k.Address(form)
	}
}

func (p *plugin) signingKey(ctx context.Context, s Secret) (sign.Key, error) {
	if s.Kind != kindSigner {
		return nil, errNotSigner
	}
	raw, err := p.readValue(ctx, s)
	if err != nil {
		return nil, err
	}
	key, err := sign.Parse(raw)
	if err != nil {
		return nil, err
	}
	if key.Algorithm() != s.Algorithm || hex.EncodeToString(key.Public()) != s.Public {
		return nil, errOtherKey
	}
	return key, nil
}

func (p *plugin) exportKeyCmd(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	var in exportKeyArgs
	if err := decode(cmd.Args, &in); err != nil {
		return nil, err
	}
	s, path, err := p.checkKeyExport(ctx, in)
	if err != nil {
		return nil, err
	}
	ask := map[string]any{"title": "Write the private key of " + s.Name + " to a file", "command": cmd.ID, "args": map[string]string{"key": s.Name, "file": clipLine(path, maxNameShown*2)}, "body": "Anyone who reads the file can sign."}
	if err := p.h.Call(ctx, approveMethod, ask, nil); err != nil {
		return nil, fmt.Errorf("the key was not written: %w", err)
	}
	return p.exportKey(ctx, s, path)
}

func (p *plugin) checkKeyExport(ctx context.Context, in exportKeyArgs) (Secret, string, error) {
	s, ok, err := p.secret(ctx, in.Name)
	switch {
	case err != nil:
		return Secret{}, "", err
	case !ok:
		return Secret{}, "", fmt.Errorf("there is no secret %s", clipLine(in.Name, maxNameShown))
	case s.Kind != kindSigner:
		return Secret{}, "", errNotSigner
	}
	path, err := userPath(in.Path)
	if err != nil {
		return Secret{}, "", err
	}
	if _, err := os.Lstat(path); err == nil {
		return Secret{}, "", errFileExists
	}
	return s, path, nil
}

func (p *plugin) exportKey(ctx context.Context, s Secret, path string) (exportKeyReply, error) {
	key, err := p.signingKey(ctx, s)
	if err != nil {
		return exportKeyReply{}, err
	}
	text, err := sign.Export(key)
	if err != nil {
		return exportKeyReply{}, errors.New("the key cannot be written in this form")
	}
	if _, err := p.audit(ctx, Record{Caller: callerUser, Secret: s.Name, Mode: modeChange, Decision: decisionExported, Target: clipLine(path, maxLine)}); err != nil {
		return exportKeyReply{}, err
	}
	f, err := newUserFile(path)
	if err != nil {
		return exportKeyReply{}, err
	}
	_, err = f.Write(text)
	if err = errors.Join(err, f.Close()); err != nil {
		return exportKeyReply{}, errors.Join(errors.New("the file was not written"), os.Remove(path))
	}
	return exportKeyReply{Path: path}, nil
}
