package boardwire

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const ownerAddress = "user:"

var (
	keyForm  = regexp.MustCompile(`^[a-z]+(/[A-Za-z0-9_.-]{1,100}){0,2}$`)
	hashForm = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type Envelope struct {
	Key   string   `json:"key"`
	Kind  string   `json:"kind"`
	Board string   `json:"board"`
	Card  string   `json:"card,omitempty"`
	Hash  string   `json:"hash"`
	To    string   `json:"to,omitempty"`
	Open  bool     `json:"open,omitempty"`
	Blobs []string `json:"blobs,omitempty"`
}

type Record struct {
	Envelope
	Body json.RawMessage `json:"body"`
}

type Revision struct {
	N  int64  `json:"n"`
	ID string `json:"id"`
}

func Seal(body Body) (Record, error) {
	env, err := body.envelope()
	if err != nil {
		return Record{}, err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Record{}, err
	}
	env.Hash = hashOf(raw)
	rec := Record{Envelope: env, Body: raw}
	return rec, checkForm(rec)
}

func (r Record) Decode() (Body, error) {
	switch r.Kind {
	case KindBoard:
		return decode[Board](r.Body)
	case KindCard:
		return decode[Card](r.Body)
	case KindEntry:
		return decode[Entry](r.Body)
	case KindRequest:
		return decode[Request](r.Body)
	case KindAgent:
		return decode[Agent](r.Body)
	case KindDocs:
		return decode[StepDocs](r.Body)
	case KindDossier:
		return decode[Dossier](r.Body)
	case KindPerson:
		return decode[Person](r.Body)
	}
	return nil, fmt.Errorf("record kind %q is not known", r.Kind)
}

func (r Record) CheckSeal() error {
	if err := checkForm(r); err != nil {
		return err
	}
	if hashOf(r.Body) != r.Hash {
		return fmt.Errorf("record %s: the body has another hash", r.Key)
	}
	return nil
}

func (r Record) Check() error {
	if err := r.CheckSeal(); err != nil {
		return err
	}
	body, err := r.Decode()
	if err != nil {
		return fmt.Errorf("record %s: %w", r.Key, err)
	}
	want, err := body.envelope()
	if err != nil {
		return fmt.Errorf("record %s: %w", r.Key, err)
	}
	if want.Key != r.Key || want.Board != r.Board || want.Card != r.Card || want.To != r.To || want.Open != r.Open || !slices.Equal(want.Blobs, r.Blobs) {
		return fmt.Errorf("record %s: the envelope does not fit the body", r.Key)
	}
	if slices.ContainsFunc(body.addresses(), func(a string) bool { return strings.HasPrefix(a, ownerAddress) }) {
		return fmt.Errorf("record %s holds an address of one Mac", r.Key)
	}
	return nil
}

func (e *Envelope) name(sum string) {
	if sum != "" && !slices.Contains(e.Blobs, sum) {
		e.Blobs = append(e.Blobs, sum)
	}
}

func (e *Envelope) nameDoc(doc Doc) error {
	if doc.SHA256 == "" {
		return nil
	}
	if err := CheckPlace(doc.Place); err != nil {
		return err
	}
	e.name(doc.SHA256)
	for _, img := range doc.Images {
		if err := CheckPlace(img.Place); err != nil {
			return err
		}
		e.name(img.SHA256)
	}
	return nil
}

func ValidHash(sum string) bool {
	return hashForm.MatchString(sum)
}

func decode[T Body](raw json.RawMessage) (Body, error) {
	var out T
	err := json.Unmarshal(raw, &out)
	return out, err
}

func checkForm(r Record) error {
	if !keyForm.MatchString(r.Key) || strings.Contains(r.Key, "..") {
		return fmt.Errorf("record key %q is not valid", r.Key)
	}
	if r.Board == "" {
		return errors.New("a record needs its board")
	}
	for _, sum := range r.Blobs {
		if !ValidHash(sum) {
			return fmt.Errorf("record %s: %q is not a sha256", r.Key, sum)
		}
	}
	return nil
}

func CheckPlace(place string) error {
	if !filepath.IsLocal(place) || strings.Contains(place, `\`) {
		return fmt.Errorf("document place %q is not inside the board", place)
	}
	return nil
}

func hashOf(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
