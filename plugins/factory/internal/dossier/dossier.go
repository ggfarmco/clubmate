package dossier

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/id"
	"clubmate/plugins/internal/factoryapi"
)

const (
	KindDesign = "design"
	KindPlan   = "plan"
	KindSpec   = "spec"
	KindOther  = "other"

	prefixDocument = "fdoc"
	prefixVersion  = "fdv"
	prefixDecision = "fd"

	maxRecord = 240 << 10
)

var (
	errNotLoaded = errors.New("the documents and decisions of this workspace are not read yet")
	errNoCard    = errors.New("a dossier needs its card")
	ErrFull      = errors.New("this card has no room for more documents and decisions: end the step without docs and decisions and write them in the notes")
)

type Dossier struct {
	Filled    bool       `json:"filled,omitempty"`
	Documents []Document `json:"documents,omitempty"`
	Decisions []Decision `json:"decisions,omitempty"`
}

type Document struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Name     string    `json:"name"`
	Versions []Version `json:"versions"`
}

type Version struct {
	ID     string    `json:"id"`
	Tree   string    `json:"tree,omitempty"`
	Place  string    `json:"place,omitempty"`
	Ext    string    `json:"ext,omitempty"`
	Title  string    `json:"title,omitempty"`
	Size   int64     `json:"size,omitempty"`
	Step   string    `json:"step,omitempty"`
	Run    string    `json:"run,omitempty"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
	Named  bool      `json:"named,omitempty"`
	Origin Origin    `json:"origin,omitzero"`
	NoCopy string    `json:"noCopy,omitempty"`
	Again  HandOver  `json:"again,omitzero"`
}

type HandOver struct {
	Step string    `json:"step"`
	At   time.Time `json:"at"`
}

type Origin struct {
	Path    string `json:"path,omitempty"`
	Place   string `json:"place,omitempty"`
	Ignored bool   `json:"ignored,omitempty"`
	Dotted  bool   `json:"dotted,omitempty"`
	Known   bool   `json:"known,omitempty"`

	Images []Origin `json:"images,omitempty"`
}

type Decision struct {
	ID       string     `json:"id"`
	Step     string     `json:"step,omitempty"`
	Run      string     `json:"run,omitempty"`
	Round    time.Time  `json:"round,omitzero"`
	By       string     `json:"by,omitempty"`
	At       time.Time  `json:"at"`
	What     string     `json:"what"`
	Why      string     `json:"why"`
	Rejected []Rejected `json:"rejected,omitempty"`
	Replaces string     `json:"replaces,omitempty"`
}

type Rejected struct {
	What string `json:"what"`
	Why  string `json:"why,omitempty"`
}

type Source struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Title string `json:"-"`
	Root  string `json:"-"`
}

type Copy struct {
	Source Source
	Tree   string
	Place  string
	Ext    string
	Title  string
	Size   int64
	Origin Origin
	NoCopy string
}

type Change struct {
	Step      string
	Run       string
	By        string
	Round     time.Time
	At        time.Time
	Copies    []Copy
	Decisions []Decision
	Filled    bool
}

type Recorded struct {
	Versions  []string
	Lines     []string
	Decisions []string
}

type Module struct {
	ports Ports
	root  string
	locks sync.Map

	mu    sync.RWMutex
	cards map[string]map[string]Dossier
}

func New(p Ports, root string) *Module {
	return &Module{ports: p, root: root, cards: map[string]map[string]Dossier{}}
}

func (m *Module) Load(ctx context.Context, ws string) error {
	if m.loaded(ws) {
		return nil
	}
	prefix := recordKey(ws, "")
	keys, err := m.ports.Storage.StorageList(ctx, prefix)
	if err != nil {
		return fmt.Errorf("list documents and decisions: %w", err)
	}
	cards := make(map[string]Dossier, len(keys))
	for _, key := range keys {
		var d Dossier
		ok, err := m.ports.Storage.StorageGet(ctx, key, &d)
		if err != nil {
			return fmt.Errorf("read %s: %w", key, err)
		}
		if ok {
			cards[strings.TrimPrefix(key, prefix)] = d
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cards[ws] == nil {
		m.cards[ws] = cards
	}
	return nil
}

func (m *Module) Of(ws, card string) Dossier {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cards[ws][card].clone()
}

func (m *Module) Record(ctx context.Context, ws, card string, ch Change) (Recorded, error) {
	added := len(ch.Copies)+len(ch.Decisions) > 0
	if card == "" && (added || !ch.Filled) {
		return Recorded{}, errNoCard
	}
	if !added && !ch.Filled {
		return Recorded{}, nil
	}
	defer m.lock(ws, card)()
	if !m.loaded(ws) {
		return Recorded{}, errNotLoaded
	}
	have := m.Of(ws, card)
	next, done := have.clone().with(ch, id.New)
	if reflect.DeepEqual(have, next) {
		return done, nil
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return Recorded{}, err
	}
	if len(raw) > maxRecord {
		return Recorded{}, ErrFull
	}
	if err := m.ports.Storage.StorageSet(ctx, recordKey(ws, card), next); err != nil {
		return Recorded{}, fmt.Errorf("store the documents and decisions: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cards[ws][card] = next
	return done, nil
}

func (m *Module) Drop(ctx context.Context, ws, card string) error {
	if card == "" {
		return errNoCard
	}
	defer m.lock(ws, card)()
	if err := m.ports.Storage.StorageDelete(ctx, recordKey(ws, card)); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.cards[ws], card)
	m.mu.Unlock()
	folder := m.Folder(ws, card)
	if folder == "" {
		return nil
	}
	return os.RemoveAll(folder)
}

func (m *Module) Folder(ws, card string) string {
	if m == nil {
		return ""
	}
	return factoryapi.DossierFolder(m.root, ws, card)
}

func (m *Module) Path(ws, card string, v Version) string {
	folder := m.Folder(ws, card)
	if folder == "" || v.Tree == "" || v.Place == "" {
		return ""
	}
	return filepath.Join(folder, v.Tree, v.Place)
}

func (d Dossier) clone() Dossier {
	d.Documents = slices.Clone(d.Documents)
	for i := range d.Documents {
		d.Documents[i].Versions = slices.Clone(d.Documents[i].Versions)
		for j := range d.Documents[i].Versions {
			from := &d.Documents[i].Versions[j].Origin
			from.Images = slices.Clone(from.Images)
		}
	}
	d.Decisions = slices.Clone(d.Decisions)
	for i := range d.Decisions {
		d.Decisions[i].Rejected = slices.Clone(d.Decisions[i].Rejected)
	}
	return d
}

func (m *Module) loaded(ws string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cards[ws] != nil
}

func (m *Module) lock(ws, card string) func() {
	mu, _ := m.locks.LoadOrStore(recordKey(ws, card), &sync.Mutex{})
	held := mu.(*sync.Mutex)
	held.Lock()
	return held.Unlock
}

func recordKey(ws, card string) string {
	return "dossier/" + ws + "/" + card
}
