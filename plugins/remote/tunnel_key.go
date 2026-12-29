package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/tunnel"
	"clubmate/plugins/internal/keychain"
)

const (
	keychainService = "Clubmate tunnel key"
	keychainLabel   = "Clubmate relay key"
	oldSuffix       = ".old"
	keyUnreadable   = "relay key not readable from the Keychain"
)

var errNoKey = errors.New("no machine key")

// Keep the main account intact. The separate record also journals a rotation
// while the core has the corresponding public intent.
type machineRecord struct {
	contract.MachineBinding
	WitnessPending bool
	Previous       []byte
	Until          time.Time
	Pending        *rotationIntent
}

type vault struct {
	primary, record, old keychain.Store
}

type keyStore interface {
	attach(context.Context, kvStore) (*machineCheck, error)
	open() (vault, error)
}

type machineAccount string

func newKeyStore(account string) keyStore { return machineAccount(account) }

func (a machineAccount) open() (vault, error) {
	id := string(a)
	if id == "" || strings.HasSuffix(id, oldSuffix) || strings.ContainsAny(id, "\x00\r\n") {
		return vault{}, errAdmission
	}
	// A test app must not reach the Keychain of the user. Its key lies inside its state, so there a copy of the state is no proof.
	if os.Getenv(testModeEnv) == "1" {
		dir := pluginsdk.StateDir()
		if !filepath.IsAbs(dir) {
			return vault{}, errAdmission
		}
		dir = filepath.Join(dir, "tunnel-key")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return vault{}, err
		}
		return filesIn(dir, id), nil
	}
	return platformVault(id)
}

func fingerprint(id string) (string, error) {
	s := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(id), "-", ""))
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 16 || bytes.Equal(b, make([]byte, 16)) || bytes.Equal(b, bytes.Repeat([]byte{255}, 16)) {
		return "", errAdmission
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte("Clubmate machine v1\x00"+s))), nil
}

type keychainStore struct {
	bin, account, service string
}

func (k keychainStore) item() keychain.Item {
	return keychain.Item{Bin: k.bin, Account: k.account, Service: k.service, Label: keychainLabel, Missing: errNoKey, Unreadable: keyUnreadable}
}

// Item.Load combines an empty success with exit 44. Only exit 44 permits
// setup. Use the non-interactive read verb, with no secret on argv.
func (k keychainStore) Load(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, k.bin, "find-generic-password", "-s", k.service, "-a", k.account, "-w")
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 44 {
		return "", errNoKey
	}
	if err != nil || len(bytes.TrimSpace(out)) == 0 {
		return "", errors.New(keyUnreadable)
	}
	return strings.TrimSpace(string(out)), nil
}
func (k keychainStore) Save(ctx context.Context, value string) error {
	return k.item().Save(ctx, value)
}
func (k keychainStore) Remove(ctx context.Context) error { return k.item().Remove(ctx) }

type privateFile string

func checkOwner(path string, mode os.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode() != mode || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errAdmission
	}
	return nil
}
func (f privateFile) check() error {
	if err := checkOwner(filepath.Dir(string(f)), os.ModeDir|0700); err != nil {
		return err
	}
	err := checkOwner(string(f), 0600)
	if errors.Is(err, os.ErrNotExist) {
		return errNoKey
	}
	return err
}
func (f privateFile) Load(ctx context.Context) (string, error) {
	if err := f.check(); err != nil {
		return "", err
	}
	data, err := files.ReadAtMost(string(f), 16<<10)
	if err != nil {
		return "", err
	}
	if len(data) == 0 || len(data) > 16<<10 {
		return "", errAdmission
	}
	return string(data), ctx.Err()
}
func (f privateFile) Save(ctx context.Context, value string) error {
	if err := f.check(); err != nil && !errors.Is(err, errNoKey) {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return files.ReplaceSynced(string(f), []byte(value), 0600)
}
func (f privateFile) Remove(ctx context.Context) error {
	if err := f.check(); err != nil {
		return err
	}
	return os.Remove(string(f))
}
func fileVault(dir, state, id string) (vault, error) {
	if !filepath.IsAbs(dir) || !filepath.IsAbs(state) || id == "" {
		return vault{}, errAdmission
	}
	root, err := filepath.EvalSymlinks(state)
	if err != nil {
		return vault{}, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return vault{}, err
	}
	if err = checkOwner(dir, os.ModeDir|0700); err != nil {
		return vault{}, err
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return vault{}, err
	}
	rel, err := filepath.Rel(root, real)
	if err != nil || filepath.IsLocal(rel) {
		return vault{}, errAdmission
	}
	return filesIn(real, id), nil
}

func filesIn(dir, id string) vault {
	path := filepath.Join(dir, fmt.Sprintf("%x", sha256.Sum256([]byte(id))))
	return vault{privateFile(path), privateFile(path + ".binding"), privateFile(path + oldSuffix)}
}

func readStatic(ctx context.Context, store keychain.Store) (*tunnel.Static, error) {
	s, err := store.Load(ctx)
	if err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != tunnel.KeySize || bytes.Equal(b, make([]byte, tunnel.KeySize)) {
		return nil, errAdmission
	}
	return tunnel.LoadStatic(b)
}
func saveStatic(ctx context.Context, store keychain.Store, s *tunnel.Static) error {
	return store.Save(ctx, base64.StdEncoding.EncodeToString(s.Bytes()))
}
func (v vault) binding(ctx context.Context) (machineRecord, error) {
	s, err := v.record.Load(ctx)
	if err != nil {
		return machineRecord{}, err
	}
	var r machineRecord
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(b, &r) != nil || r.Computer == "" || r.Generation == "" || r.Fingerprint == "" || len(r.PublicKey) != tunnel.KeySize {
		return machineRecord{}, errAdmission
	}
	if r.WitnessPending && (r.Pending != nil || len(r.Previous) != 0) || (len(r.Previous) != 0 && len(r.Previous) != tunnel.KeySize) || (len(r.Previous) == 0) != r.Until.IsZero() {
		return machineRecord{}, errAdmission
	}
	if p := r.Pending; p != nil && (len(p.Next) != tunnel.KeySize || bytes.Equal(p.Next, make([]byte, tunnel.KeySize)) || p.Until.IsZero()) {
		return machineRecord{}, errAdmission
	}
	return r, nil
}
func (v vault) save(ctx context.Context, r machineRecord) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return v.record.Save(ctx, base64.StdEncoding.EncodeToString(b))
}
