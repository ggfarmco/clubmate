package sdui

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"maps"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	rootID   = "$"
	autoMark = "#"
)

var (
	ErrDuplicateID = errors.New("tree has a repeated id")
	ErrReservedID  = errors.New("id has the form of an auto id")

	errNoType       = errors.New("tree node has no type")
	errBadProps     = errors.New("tree node props is not an object")
	errBadChildren  = errors.New("tree node children is not an array")
	errBadString    = errors.New("tree node field is not a string")
	errTrailingData = errors.New("trailing data after the tree")
	errEmptyValue   = errors.New("empty value")
	errBadValue     = errors.New("value is not valid JSON")
)

type Keyed struct {
	nodes []keyedNode
	byID  map[string]int32

	inputLen, autoIDLen int

	once sync.Once
	json []byte
}

type keyedNode struct {
	id, typ  string
	props    map[string]json.RawMessage
	fields   map[string]json.RawMessage
	parent   int32
	children []int32
	sub      uint64
}

type draftNode struct {
	id, typ  string
	props    map[string]json.RawMessage
	fields   map[string]json.RawMessage
	children []*draftNode
	parent   *draftNode
}

func IndexKeyed(tree []byte) (*Keyed, error) {
	root, err := readRoot(tree)
	if err != nil {
		return nil, err
	}
	if root.id != rootID && isAutoID(root.id) {
		return nil, fmt.Errorf("%w: %s", ErrReservedID, root.id)
	}
	if err := assignIDs(root, true); err != nil {
		return nil, err
	}
	return buildKeyed(root, len(tree))
}

func IndexSlot(tree []byte) (*Keyed, error) {
	root, err := readRoot(tree)
	if err != nil {
		return nil, err
	}
	if err := assignIDs(root, false); err != nil {
		return nil, err
	}
	return buildKeyed(root, len(tree))
}

func (k *Keyed) JSON() []byte {
	k.once.Do(func() {
		k.json = k.appendNode(make([]byte, 0, k.plainLen()+k.autoIDLen), 0, false)
	})
	return k.json
}

func (k *Keyed) JSONWithoutAutoIDs() []byte {
	return k.appendNode(make([]byte, 0, k.plainLen()), 0, true)
}

func (k *Keyed) ChildrenJSON(id string) []json.RawMessage {
	i, ok := k.byID[id]
	if !ok {
		return nil
	}
	var out []json.RawMessage
	for _, c := range k.nodes[i].children {
		out = append(out, k.appendNode(nil, c, true))
	}
	return out
}

func (k *Keyed) plainLen() int {
	return cmp.Or(k.inputLen, 64*len(k.nodes))
}

type KeyedNode struct {
	ID     string
	Type   string
	Parent string
	Next   string
	Props  map[string]json.RawMessage
	Fields map[string]json.RawMessage
}

func (k *Keyed) Walk(visit func(KeyedNode) bool) {
	k.walk(0, "", visit)
}

func (k *Keyed) walk(i int32, next string, visit func(KeyedNode) bool) {
	n := &k.nodes[i]
	parent := ""
	if n.parent >= 0 {
		parent = k.nodes[n.parent].id
	}
	if !visit(KeyedNode{ID: n.id, Type: n.typ, Parent: parent, Next: next, Props: n.props, Fields: n.fields}) {
		return
	}
	for j, c := range n.children {
		after := ""
		if j+1 < len(n.children) {
			after = k.nodes[n.children[j+1]].id
		}
		k.walk(c, after, visit)
	}
}

func (k *Keyed) IsAutoID(id string) bool {
	_, ok := k.byID[id]
	return ok && isAutoID(id)
}

func (k *Keyed) Hash() string {
	sum := sha256.Sum256(k.JSON())
	return hex.EncodeToString(sum[:16])
}

func (k *Keyed) appendNode(dst []byte, i int32, plain bool) []byte {
	n := &k.nodes[i]
	dst = n.appendHead(dst, plain, "")
	if len(n.children) > 0 {
		dst = append(dst, `,"children":[`...)
		for j, c := range n.children {
			if j > 0 {
				dst = append(dst, ',')
			}
			dst = k.appendNode(dst, c, plain)
		}
		dst = append(dst, ']')
	}
	return append(dst, '}')
}

func (n *keyedNode) appendHead(dst []byte, plain bool, skip string) []byte {
	dst = append(dst, `{"type":`...)
	dst = appendQuoted(dst, n.typ)
	if !plain || !isAutoID(n.id) {
		dst = append(dst, `,"id":`...)
		dst = appendQuoted(dst, n.id)
	}
	for _, key := range slices.Sorted(maps.Keys(n.fields)) {
		dst = append(dst, ',')
		dst = appendQuoted(dst, key)
		dst = append(dst, ':')
		dst = append(dst, n.fields[key]...)
	}
	props := n.props
	if _, ok := props[skip]; ok {
		props = maps.Clone(props)
		delete(props, skip)
	}
	if len(props) > 0 {
		dst = append(dst, `,"props":{`...)
		dst = appendMap(dst, props)
		dst = append(dst, '}')
	}
	return dst
}

func appendMap(dst []byte, m map[string]json.RawMessage) []byte {
	for j, key := range slices.Sorted(maps.Keys(m)) {
		if j > 0 {
			dst = append(dst, ',')
		}
		dst = appendQuoted(dst, key)
		dst = append(dst, ':')
		dst = append(dst, m[key]...)
	}
	return dst
}

func readRoot(tree []byte) (*draftNode, error) {
	dec := newTreeDecoder(tree)
	root, err := readDraft(dec, &valueWriter{})
	if err != nil {
		return nil, err
	}
	if _, err := dec.ReadToken(); err != io.EOF {
		return nil, errTrailingData
	}
	if root.id == "" {
		root.id = rootID
	}
	return root, nil
}

func readDraft(dec *jsontext.Decoder, w *valueWriter) (*draftNode, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	if tok.Kind() != '{' {
		return nil, errNotNode
	}
	var n draftNode
	for dec.PeekKind() != '}' {
		name, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		switch name.String() {
		case "type":
			n.typ, err = readString(dec)
		case "id":
			n.id, err = readString(dec)
		case "props":
			n.props, err = readProps(dec, w)
		case "children":
			err = readChildren(dec, w, &n)
		default:
			err = readField(dec, w, &n, name.String())
		}
		if err != nil {
			return nil, err
		}
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	if n.typ == "" {
		return nil, errNoType
	}
	return &n, nil
}

func readField(dec *jsontext.Decoder, w *valueWriter, n *draftNode, name string) error {
	v, err := dec.ReadValue()
	if err != nil || string(v) == "null" {
		return err
	}
	c, err := w.canonical(v)
	if err != nil {
		return err
	}
	if n.fields == nil {
		n.fields = map[string]json.RawMessage{}
	}
	n.fields[name] = c
	return nil
}

func readString(dec *jsontext.Decoder) (string, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return "", err
	}
	switch tok.Kind() {
	case 'n':
		return "", nil
	case '"':
		return tok.String(), nil
	}
	return "", errBadString
}

func readProps(dec *jsontext.Decoder, w *valueWriter) (map[string]json.RawMessage, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	switch tok.Kind() {
	case 'n':
		return nil, nil
	case '{':
	default:
		return nil, errBadProps
	}
	props := map[string]json.RawMessage{}
	for dec.PeekKind() != '}' {
		name, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		key := name.String()
		v, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		if string(v) == "null" {
			delete(props, key)
			continue
		}
		c, err := w.canonical(v)
		if err != nil {
			return nil, err
		}
		props[key] = c
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	if len(props) == 0 {
		return nil, nil
	}
	return props, nil
}

func readChildren(dec *jsontext.Decoder, w *valueWriter, parent *draftNode) error {
	tok, err := dec.ReadToken()
	if err != nil {
		return err
	}
	switch tok.Kind() {
	case 'n':
		return nil
	case '[':
	default:
		return errBadChildren
	}
	for dec.PeekKind() != ']' {
		child, err := readDraft(dec, w)
		if err != nil {
			return err
		}
		child.parent = parent
		parent.children = append(parent.children, child)
	}
	_, err = dec.ReadToken()
	return err
}

type valueWriter struct {
	buf bytes.Buffer
	enc *jsontext.Encoder
}

func (w *valueWriter) canonical(v []byte) (json.RawMessage, error) {
	v = bytes.TrimSpace(v)
	if len(v) == 0 {
		return nil, errEmptyValue
	}
	switch v[0] {
	case '{', '[':
	case '"':
		if !bytes.Contains(v, []byte{'\\'}) && jsontext.Value(v).IsValid() {
			return bytes.Clone(v), nil
		}
	default:
		if !jsontext.Value(v).IsValid() {
			return nil, errBadValue
		}
		return bytes.Clone(v), nil
	}
	if w.enc == nil {
		w.enc = jsontext.NewEncoder(&w.buf, jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true), jsontext.PreserveRawStrings(false))
	}
	w.buf.Reset()
	if err := w.enc.WriteValue(v); err != nil {
		return nil, err
	}
	return bytes.Clone(bytes.TrimSuffix(w.buf.Bytes(), []byte{'\n'})), nil
}

func assignIDs(n *draftNode, reserved bool) error {
	var counters map[string]int
	for _, c := range n.children {
		if c.id != "" && (!reserved || !isAutoID(c.id)) {
			continue
		}
		if counters == nil {
			counters = map[string]int{}
		}
		want := n.id + "/" + c.typ + autoMark + strconv.Itoa(counters[c.typ])
		counters[c.typ]++
		if c.id != "" && c.id != want {
			return fmt.Errorf("%w: %s", ErrReservedID, c.id)
		}
		c.id = want
	}
	for _, c := range n.children {
		if err := assignIDs(c, reserved); err != nil {
			return err
		}
	}
	return nil
}

func isAutoID(id string) bool {
	return id == rootID || strings.Contains(id, autoMark)
}

func buildKeyed(root *draftNode, inputLen int) (*Keyed, error) {
	k := &Keyed{byID: map[string]int32{}, inputLen: inputLen}
	if err := k.flatten(root, -1); err != nil {
		return nil, err
	}
	return k, nil
}

func (k *Keyed) flatten(n *draftNode, parent int32) error {
	if _, ok := k.byID[n.id]; ok {
		return fmt.Errorf("%w: %s", ErrDuplicateID, n.id)
	}
	i := int32(len(k.nodes))
	k.byID[n.id] = i
	if isAutoID(n.id) {
		k.autoIDLen += len(`,"id":""`) + len(n.id)
	}
	k.nodes = append(k.nodes, keyedNode{id: n.id, typ: n.typ, props: n.props, fields: n.fields, parent: parent})
	if len(n.children) > 0 {
		k.nodes[i].children = make([]int32, 0, len(n.children))
	}
	for _, c := range n.children {
		child := int32(len(k.nodes))
		if err := k.flatten(c, i); err != nil {
			return err
		}
		k.nodes[i].children = append(k.nodes[i].children, child)
	}
	k.nodes[i].sub = k.hashSubtree(i)
	return nil
}

func (k *Keyed) hashSubtree(i int32) uint64 {
	n := &k.nodes[i]
	h := mixHash(maphash.String(treeSeed, n.typ), maphash.String(treeSeed, n.id))
	var props uint64
	for key, v := range n.props {
		props += mixHash(maphash.String(treeSeed, key), maphash.Bytes(treeSeed, v))
	}
	var fields uint64
	for key, v := range n.fields {
		fields += mixHash(maphash.String(treeSeed, key), maphash.Bytes(treeSeed, v))
	}
	h = mixHash(mixHash(h, props), fields)
	for _, c := range n.children {
		h = mixHash(h, k.nodes[c].sub)
	}
	return h
}

func mixHash(a, b uint64) uint64 {
	return (bits.RotateLeft64(a, 23) ^ b) * 0x9e3779b97f4a7c15
}

func (k *Keyed) draft(i int32, parent *draftNode) *draftNode {
	n := &k.nodes[i]
	d := &draftNode{id: n.id, typ: n.typ, props: n.props, fields: n.fields, parent: parent}
	if len(n.children) > 0 {
		d.children = make([]*draftNode, len(n.children))
		for j, c := range n.children {
			d.children[j] = k.draft(c, d)
		}
	}
	return d
}

func appendQuoted(dst []byte, s string) []byte {
	out, err := jsontext.AppendQuote(dst, s)
	if err != nil {
		return append(dst, `""`...)
	}
	return out
}
func newTreeDecoder(b []byte) *jsontext.Decoder {
	return jsontext.NewDecoder(bytes.NewReader(b), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
}

var treeSeed = maphash.MakeSeed()
var errNotNode = errors.New("tree node is not an object")
