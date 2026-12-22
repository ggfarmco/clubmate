package sign

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	domainType = "EIP712Domain"
	maxFields  = 512

	hyperliquidDomain  = "Exchange"
	hyperliquidPrimary = "Agent"
	hyperliquidChain   = "1337"
)

var (
	typeName   = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$:]*$`)
	fieldType  = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$:]*(\[[0-9]*\])*$`)
	arrayType  = regexp.MustCompile(`^(.+)\[([0-9]*)\]$`)
	numberType = regexp.MustCompile(`^(u?int)([0-9]+)$`)
	bytesType  = regexp.MustCompile(`^bytes([0-9]+)$`)
	atomicType = regexp.MustCompile(`^(address|bool|string|bytes[0-9]*|u?int[0-9]*)$`)

	domainFields = []typedField{{"name", "string"}, {"version", "string"}, {"chainId", "uint256"}, {"verifyingContract", "address"}, {"salt", "bytes32"}}
)

type typedField struct {
	name string
	kind string
}

type typedData struct {
	types   map[string][]typedField
	lines   []Line
	skipped []string
}

func decodeEIP712(v any, key Key) (Request, error) {
	doc, ok := v.(*object)
	if !ok || len(doc.others("types", "primaryType", "domain", "message")) > 0 {
		return Request{}, errors.New("write {types, primaryType, domain, message}")
	}
	primary, err := doc.text("primaryType")
	if err != nil {
		return Request{}, err
	}
	domain, err := doc.object("domain")
	if err != nil {
		return Request{}, err
	}
	message, err := doc.object("message")
	if err != nil {
		return Request{}, err
	}
	d, err := typedDataOf(doc, domain)
	if err != nil {
		return Request{}, err
	}
	if primary == domainType || d.types[primary] == nil {
		return Request{}, errors.New("primaryType: this type is not in types")
	}
	separator, err := d.hashStruct("", domainType, domain)
	if err != nil {
		return Request{}, fmt.Errorf("domain: %w", err)
	}
	if len(d.skipped) > 0 {
		return Request{}, fmt.Errorf("domain: %s is not in the type of the domain", quote(d.skipped[0]))
	}
	d.lines = nil
	hash, err := d.hashStruct("", primary, message)
	if err != nil {
		return Request{}, fmt.Errorf("message: %w", err)
	}
	req := Request{Primary: primary, Digest: keccak([]byte{0x19, 0x01}, separator, hash)}
	if id, ok := number(domain.values["chainId"]); ok {
		req.Chain = id.String()
	}
	req.Domain, _ = domain.values["name"].(string)
	if contract, err := addressOf(domain.values["verifyingContract"]); err == nil {
		req.To = checksumAddress(contract)
	}
	own, err := key.Address(AddressEVM)
	if err != nil {
		return Request{}, err
	}
	d.describe(&req, d.permits(&req, message, own))
	return req, nil
}

func (d *typedData) describe(req *Request, permits []string) {
	where := "No chain"
	if req.Chain != "" {
		where = ChainName(req.Chain)
	}
	req.Title = where + " · typed data " + quoteShort(req.Primary) + " for " + quoteShort(req.Domain)
	if req.Domain == hyperliquidDomain && req.Primary == hyperliquidPrimary && req.Chain == hyperliquidChain {
		req.Title = blindTitle + "a Hyperliquid action that nobody can see"
		req.line("Better", "send the action itself as "+HyperliquidAction)
	}
	if len(permits) == 0 {
		req.unknown("typed data that moves no known token has no value that a limit can check")
	} else {
		req.Title = where + " · " + permits[0]
		if more := len(permits) - 1; more > 0 {
			req.Title += " + " + strconv.Itoa(more) + " more"
		}
		for _, text := range permits[1:] {
			req.line("Also", text)
		}
	}
	if req.To != "" {
		req.line("Contract", req.To)
	}
	req.Summary = append(req.Summary, d.lines...)
	for _, name := range d.skipped {
		req.line("Not signed", quote(name))
	}
}

func typedDataOf(doc, domain *object) (*typedData, error) {
	types, err := doc.object("types")
	if err != nil {
		return nil, err
	}
	d := &typedData{types: map[string][]typedField{}}
	for _, name := range types.keys {
		if !typeName.MatchString(name) || atomicType.MatchString(name) {
			return nil, fmt.Errorf("types: %s is no name for a type", quote(name))
		}
		list, err := types.list(name)
		if err != nil {
			return nil, fmt.Errorf("types: %w", err)
		}
		fields := []typedField{}
		for _, item := range list {
			o, ok := item.(*object)
			if !ok {
				return nil, errors.New("types: write each field as {name, type}")
			}
			field, nameErr := o.text("name")
			kind, kindErr := o.text("type")
			if err := errors.Join(nameErr, kindErr); err != nil {
				return nil, fmt.Errorf("types: %w", err)
			}
			if !typeName.MatchString(field) || slices.ContainsFunc(fields, func(f typedField) bool { return f.name == field }) {
				return nil, fmt.Errorf("types: %s is no name for a field, or it shows twice", quote(field))
			}
			if !fieldType.MatchString(kind) {
				return nil, fmt.Errorf("types: %s is no type", quote(kind))
			}
			fields = append(fields, typedField{name: field, kind: kind})
		}
		d.types[name] = fields
	}
	if _, ok := d.types[domainType]; ok {
		return d, nil
	}
	d.types[domainType] = slices.DeleteFunc(slices.Clone(domainFields), func(f typedField) bool { return !domain.has(f.name) })
	return d, nil
}

func (d *typedData) hashStruct(path, kind string, v any) ([]byte, error) {
	o, ok := v.(*object)
	if !ok {
		return nil, fmt.Errorf("%s: an object is missing", place(path))
	}
	signature, err := d.signature(kind)
	if err != nil {
		return nil, err
	}
	out := keccak([]byte(signature))
	known := []string{}
	for _, f := range d.types[kind] {
		known = append(known, f.name)
		word, err := d.encode(join(path, f.name), f.kind, o.values[f.name])
		if err != nil {
			return nil, err
		}
		out = append(out, word...)
	}
	for _, name := range o.others(known...) {
		d.skipped = append(d.skipped, join(path, name))
	}
	return keccak(out), nil
}

func (d *typedData) signature(kind string) (string, error) {
	seen := map[string]bool{}
	var walk func(string) error
	walk = func(name string) error {
		if seen[name] {
			return nil
		}
		seen[name] = true
		for _, f := range d.types[name] {
			base := baseType(f.kind)
			if d.types[base] == nil {
				if !atomicType.MatchString(base) {
					return fmt.Errorf("types: %s is not defined", quote(f.kind))
				}
				continue
			}
			if err := walk(base); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(kind); err != nil {
		return "", err
	}
	delete(seen, kind)
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	var out strings.Builder
	for _, name := range append([]string{kind}, names...) {
		fields := make([]string, 0, len(d.types[name]))
		for _, f := range d.types[name] {
			fields = append(fields, f.kind+" "+f.name)
		}
		out.WriteString(name + "(" + strings.Join(fields, ",") + ")")
	}
	return out.String(), nil
}

func (d *typedData) encode(path, kind string, v any) ([]byte, error) {
	if array := arrayType.FindStringSubmatch(kind); array != nil {
		return d.encodeList(path, array[1], array[2], v)
	}
	if d.types[kind] != nil {
		return d.hashStruct(path, kind, v)
	}
	word, shown, err := atomic(kind, v)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", place(path), err)
	}
	if len(d.lines) >= maxFields {
		return nil, errors.New("too many fields to show")
	}
	d.lines = append(d.lines, Line{Label: path, Value: shown})
	return word, nil
}

func (d *typedData) encodeList(path, kind, size string, v any) ([]byte, error) {
	list, ok := v.([]any)
	if !ok || size != "" && size != strconv.Itoa(len(list)) {
		return nil, fmt.Errorf("%s: a list of the right length is missing", place(path))
	}
	if len(list) == 0 {
		d.lines = append(d.lines, Line{Label: path, Value: "empty list"})
	}
	var out []byte
	for i, item := range list {
		word, err := d.encode(path+"["+strconv.Itoa(i)+"]", kind, item)
		if err != nil {
			return nil, err
		}
		out = append(out, word...)
	}
	return keccak(out), nil
}

func atomic(kind string, v any) (word []byte, shown string, err error) {
	switch kind {
	case "address":
		raw, err := addressOf(v)
		if err != nil {
			return nil, "", err
		}
		return padLeft(raw), checksumAddress(raw), nil
	case "bool":
		b, ok := v.(bool)
		if !ok {
			return nil, "", errors.New("true or false is missing")
		}
		word := make([]byte, hashSize)
		if b {
			word[hashSize-1] = 1
		}
		return word, yesNo(b), nil
	case "string":
		s, ok := v.(string)
		if !ok {
			return nil, "", errors.New("a text is missing")
		}
		return keccak([]byte(s)), quote(s), nil
	case "bytes":
		raw, ok := hexBytes(v)
		if !ok {
			return nil, "", errors.New("write the bytes as 0x…")
		}
		return keccak(raw), hex0x(raw), nil
	}
	if m := bytesType.FindStringSubmatch(kind); m != nil {
		size, _ := strconv.Atoi(m[1])
		raw, ok := hexBytes(v)
		if !ok || size < 1 || size > hashSize || len(raw) != size {
			return nil, "", fmt.Errorf("write exactly %s bytes as 0x…", m[1])
		}
		return append(slices.Clone(raw), make([]byte, hashSize-size)...), hex0x(raw), nil
	}
	if m := numberType.FindStringSubmatch(kind); m != nil {
		return typedNumber(m[1] == "int", m[2], v)
	}
	return nil, "", fmt.Errorf("%s is no type of EIP-712", quote(kind))
}

func typedNumber(signed bool, size string, v any) (word []byte, shown string, err error) {
	bits, _ := strconv.Atoi(size)
	n, ok := number(v)
	if bits < 8 || bits > 256 || bits%8 != 0 || !ok {
		return nil, "", errors.New("a whole number is missing, or its type is not defined")
	}
	low, high := new(big.Int), new(big.Int).Lsh(big.NewInt(1), uint(bits))
	if signed {
		high.Rsh(high, 1)
		low.Neg(high)
	}
	if n.Cmp(low) < 0 || n.Cmp(high) >= 0 {
		return nil, "", errors.New("the number does not fit its type")
	}
	shown = n.String()
	if n.Sign() < 0 {
		n = new(big.Int).Add(n, new(big.Int).Add(maxUint256, big.NewInt(1)))
	}
	return n.FillBytes(make([]byte, hashSize)), shown, nil
}

func padLeft(raw []byte) []byte { return append(make([]byte, hashSize-len(raw)), raw...) }

func baseType(kind string) string {
	base, _, _ := strings.Cut(kind, "[")
	return base
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func place(path string) string {
	if path == "" {
		return "message"
	}
	return path
}
