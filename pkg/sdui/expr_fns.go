package sdui

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxUnixSeconds = 253402300799

type FuncInfo struct {
	Name     string
	Version  int
	Args     [][]ExprType
	Variadic bool
	Result   ExprType
	Tick     time.Duration
}

type exprFunc struct {
	FuncInfo
	literal bool
	impl    func(s *Scope, a []any) any
}

func Functions() []FuncInfo {
	out := make([]FuncInfo, len(exprFuncs))
	for i, f := range exprFuncs {
		out[i] = f.FuncInfo
		out[i].Args = make([][]ExprType, len(f.Args))
		for j, a := range f.Args {
			out[i].Args[j] = slices.Clone(a)
		}
	}
	return out
}

var (
	textOrList = []ExprType{TypeString, TypeList}
	numOrText  = []ExprType{TypeNumber, TypeString}
)

var exprFuncs = []exprFunc{
	{
		FuncInfo: FuncInfo{Name: "field", Version: 1, Args: [][]ExprType{{TypeString}}, Result: TypeAny},
		literal:  true,
		impl:     fnField,
	},
	{
		FuncInfo: FuncInfo{Name: "len", Version: 1, Args: [][]ExprType{textOrList}, Result: TypeNumber},
		impl:     fnLen,
	},
	{
		FuncInfo: FuncInfo{Name: "empty", Version: 1, Args: [][]ExprType{nil}, Result: TypeBool},
		impl:     fnEmpty,
	},
	{
		FuncInfo: FuncInfo{
			Name: "contains", Version: 1, Args: [][]ExprType{textOrList, nil}, Result: TypeBool,
		},
		impl: fnContains,
	},
	{
		FuncInfo: FuncInfo{Name: "trim", Version: 1, Args: [][]ExprType{{TypeString}}, Result: TypeString},
		impl:     fnTrim,
	},
	{
		FuncInfo: FuncInfo{Name: "coalesce", Version: 1, Args: [][]ExprType{nil, nil}, Result: TypeAny},
		impl:     fnCoalesce,
	},
	{
		FuncInfo: FuncInfo{
			Name: "format", Version: 1, Args: [][]ExprType{{TypeString}}, Variadic: true,
			Result: TypeString,
		},
		impl: fnFormat,
	},
	{
		FuncInfo: FuncInfo{
			Name: "plural", Version: 1, Args: [][]ExprType{{TypeNumber}, {TypeString}, {TypeString}},
			Result: TypeString,
		},
		impl: fnPlural,
	},
	{
		FuncInfo: FuncInfo{
			Name: "elapsed", Version: 1, Args: [][]ExprType{numOrText}, Result: TypeString,
			Tick: time.Second,
		},
		impl: fnElapsed,
	},
	{
		FuncInfo: FuncInfo{
			Name: "ago", Version: 1, Args: [][]ExprType{numOrText}, Result: TypeString,
			Tick: time.Second,
		},
		impl: fnAgo,
	},
}

var exprFuncByName = indexFuncs(exprFuncs)

func indexFuncs(fns []exprFunc) map[string]*exprFunc {
	m := make(map[string]*exprFunc, len(fns))
	for i := range fns {
		m[fns[i].Name] = &fns[i]
	}
	return m
}

func (f *exprFunc) validate(args []*exprNode) string {
	if len(args) < len(f.Args) || (len(args) > len(f.Args) && !f.Variadic) {
		return f.Name + " takes " + strconv.Itoa(len(f.Args)) + " arguments"
	}
	if f.literal {
		lit, ok := args[0].val.(string)
		if args[0].op != "" || !ok || lit == "" {
			return f.Name + " takes a string literal"
		}
	}
	return ""
}

func fnField(s *Scope, a []any) any {
	id, ok := a[0].(string)
	if !ok || s.Field == nil {
		return nil
	}
	return normalize(s.Field(id))
}

func fnLen(_ *Scope, a []any) any {
	switch x := a[0].(type) {
	case string:
		return float64(utf8.RuneCountInString(x))
	case []any:
		return float64(len(x))
	}
	return nil
}

func fnEmpty(_ *Scope, a []any) any {
	switch x := a[0].(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	}
	return false
}

func fnContains(_ *Scope, a []any) any {
	switch x := a[0].(type) {
	case string:
		y, ok := a[1].(string)
		if !ok {
			return nil
		}
		return strings.Contains(x, y)
	case []any:
		for _, el := range x {
			if eq, _ := equal(normalize(el), a[1]).(bool); eq {
				return true
			}
		}
		return false
	}
	return nil
}

func fnTrim(_ *Scope, a []any) any {
	s, ok := a[0].(string)
	if !ok {
		return nil
	}
	return strings.TrimFunc(s, unicode.IsSpace)
}

func fnCoalesce(_ *Scope, a []any) any {
	if a[0] != nil {
		return a[0]
	}
	return a[1]
}

func fnFormat(_ *Scope, a []any) any {
	pattern, ok := a[0].(string)
	if !ok {
		return nil
	}
	args := a[1:]
	var sb strings.Builder
	for i := 0; i < len(pattern); {
		if end := placeholderEnd(pattern, i); end > 0 {
			idx, err := strconv.Atoi(pattern[i+1 : end])
			if err != nil || idx >= len(args) {
				return nil
			}
			text, ok := formatValue(args[idx])
			if !ok {
				return nil
			}
			sb.WriteString(text)
			i = end + 1
			continue
		}
		sb.WriteByte(pattern[i])
		i++
	}
	return sb.String()
}

func placeholderEnd(pattern string, i int) int {
	if pattern[i] != '{' {
		return 0
	}
	j := i + 1
	for j < len(pattern) && isDigit(pattern[j]) {
		j++
	}
	if j == i+1 || j >= len(pattern) || pattern[j] != '}' {
		return 0
	}
	return j
}

func fnPlural(_ *Scope, a []any) any {
	n, ok := a[0].(float64)
	one, okOne := a[1].(string)
	other, okOther := a[2].(string)
	if !ok || !okOne || !okOther {
		return nil
	}
	if n == 1 {
		return one
	}
	return other
}

func fnElapsed(s *Scope, a []any) any {
	total, ok := ageSeconds(s, a[0])
	if !ok {
		return nil
	}
	h, m, sec := total/3600, total/60%60, total%60
	if h > 0 {
		return strconv.FormatInt(h, 10) + ":" + twoDigits(m) + ":" + twoDigits(sec)
	}
	return strconv.FormatInt(m, 10) + ":" + twoDigits(sec)
}

func fnAgo(s *Scope, a []any) any {
	total, ok := ageSeconds(s, a[0])
	if !ok {
		return nil
	}
	switch {
	case total < 60:
		return strconv.FormatInt(total, 10) + " s"
	case total < 3600:
		return strconv.FormatInt(total/60, 10) + " min"
	case total < 86400:
		return strconv.FormatInt(total/3600, 10) + " h"
	}
	return strconv.FormatInt(total/86400, 10) + " d"
}

func ageSeconds(s *Scope, v any) (int64, bool) {
	if s.Now.IsZero() {
		return 0, false
	}
	t, ok := toTime(v)
	if !ok {
		return 0, false
	}
	d := s.Now.Sub(t)
	if d <= 0 {
		return 0, true
	}
	return int64(min(d.Seconds(), 1e10)), true
}

func toTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case float64:
		if math.Abs(x) > maxUnixSeconds {
			return time.Time{}, false
		}
		sec := math.Floor(x)
		return time.Unix(int64(sec), int64((x-sec)*1e9)), true
	case string:
		t, err := time.Parse(time.RFC3339, x)
		return t, err == nil
	}
	return time.Time{}, false
}

func twoDigits(v int64) string {
	if v < 10 {
		return "0" + strconv.FormatInt(v, 10)
	}
	return strconv.FormatInt(v, 10)
}

func formatValue(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", true
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case float64:
		return formatNumber(x), true
	}
	return "", false
}

func formatNumber(x float64) string {
	if x == 0 {
		return "0"
	}
	abs := math.Abs(x)
	if abs >= 1e-6 && abs < 1e21 {
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	s := strconv.FormatFloat(x, 'e', -1, 64)
	if n := len(s); n >= 4 && s[n-4] == 'e' && s[n-3] == '-' && s[n-2] == '0' {
		s = s[:n-2] + s[n-1:]
	}
	return s
}
