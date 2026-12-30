package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	allowPath    = ownDir + "/allow.txt"
	ceilingPath  = ownDir + "/ceiling.txt"
	manifestName = "plugin.json"
	replayPlugin = pluginsDir + "/agents"
	mapChanged   = "map changed: "
	maxListed    = 10
	maxUsers     = 4

	checkLoose   = "loose"
	checkLocks   = "locks"
	checkOutside = "outside"
	checkBag     = "bag"
	checkPure    = "pure"
	checkMap     = "map"
	checkStarts  = "starts"
)

var compared = []string{checkLoose, checkLocks, checkOutside, checkBag}

type mechanic struct {
	name   string
	blocks bool
	advice string
	count  func(files) map[string][]item
}

var mechanics = []mechanic{
	{name: "args", advice: "decode with pluginsdk.DecodeArgs", count: inGo(`json\.Unmarshal\(cmd\.Args`, true)},
	{name: "tickers", advice: "loop with pluginsdk.Every", count: inGo(`time\.NewTicker\(`, false)},
	{name: "fakeHosts", advice: "use the shared fake Host of internal/testutil", count: inGo(`(?m)^\s*(?:type\s+)?fakeHost struct`, true)},
	{name: "screenKeys", blocks: true, advice: "What is open, chosen or on which device lives in the client, not in the storage of a plugin. Leave it out, or name the thing that is stored if it is data", count: screenKeys},
	{name: "swiftIds", advice: "use the generated CommandID", count: swiftIDs},
}

type allowance struct {
	check string
	place string
	count int
	line  int
	text  string
}

func inGo(pattern string, tests bool) func(files) map[string][]item {
	re := regexp.MustCompile(pattern)
	return func(f files) map[string][]item {
		out := map[string][]item{}
		for _, plugin := range f.plugins() {
			out[plugin] = nil
			for _, name := range f.under(plugin) {
				if path.Ext(name) == ".go" && (tests || !strings.HasSuffix(name, "_test.go")) {
					out[plugin] = append(out[plugin], matches(re, name, f[name], nil)...)
				}
			}
		}
		return out
	}
}

func swiftIDs(f files) map[string][]item {
	ids := map[string]bool{}
	for _, plugin := range f.plugins() {
		var manifest struct {
			Contributes struct {
				Commands []struct {
					ID string `json:"id"`
				} `json:"commands"`
			} `json:"contributes"`
		}
		if json.Unmarshal(f[path.Join(plugin, manifestName)], &manifest) == nil {
			for _, c := range manifest.Contributes.Commands {
				ids[strconv.Quote(c.ID)] = true
			}
		}
	}
	re := regexp.MustCompile(`"[a-z][a-z-]*\.[a-zA-Z.-]+"`)
	out := map[string][]item{}
	for _, name := range f.under(clientDir) {
		if path.Ext(name) == ".swift" {
			app := strings.Join(strings.SplitN(name, "/", 3)[:2], "/")
			out[app] = append(out[app], matches(re, name, f[name], func(m string) bool { return ids[m] })...)
		}
	}
	return out
}

func matches(re *regexp.Regexp, name string, raw []byte, keep func(string) bool) []item {
	var out []item
	for _, at := range re.FindAllIndex(raw, -1) {
		text := strings.TrimSpace(string(raw[at[0]:at[1]]))
		if keep == nil || keep(text) {
			out = append(out, item{key: name + " " + text, file: name, line: strings.Count(string(raw[:at[0]]), "\n") + 1, text: "one more hand-written " + text})
		}
	}
	return out
}

func mapOf(f files, plugin string, given []byte) (*moduleMap, error) {
	at := path.Join(plugin, mapName)
	raw, ok := f[at]
	if !ok {
		if given == nil || plugin != replayPlugin {
			return nil, nil
		}
		raw = given
	}
	return readMap(at, raw)
}

func report(tree files, given []byte) (map[string]map[string]int, error) {
	out := map[string]map[string]int{}
	put := func(place, check string, n int) {
		if out[place] == nil {
			out[place] = map[string]int{}
		}
		out[place][check] = n
	}
	for _, plugin := range tree.plugins() {
		src, err := parse(tree, plugin)
		if err != nil {
			return nil, err
		}
		m, err := mapOf(tree, plugin, given)
		if err != nil {
			return nil, err
		}
		c := newCounter(plugin, src, m, nil)
		for check, items := range c.risky(c.sectionFields()) {
			put(plugin, check, len(items))
		}
		put(plugin, checkPure, len(c.pure()))
		put(plugin, checkStarts, len(c.starts()))
		if m != nil {
			put(plugin, checkMap, len(m.check(plugin, src)))
		}
	}
	for _, m := range mechanics {
		for place, items := range m.count(tree) {
			put(place, m.name, len(items))
		}
	}
	return out, nil
}

func (c *counter) risky(fields map[string]field) map[string][]item {
	return map[string][]item{checkLoose: c.loose(), checkLocks: c.locks(), checkOutside: c.outside(fields), checkBag: c.bag()}
}

type comparison struct {
	base     files
	tree     files
	allowed  []allowance
	used     map[int]bool
	problems []item
	notes    []string
}

func compare(base, tree files, given []byte) ([]string, []string, error) {
	c := &comparison{base: base, tree: tree, used: map[int]bool{}}
	c.readAllowed()
	ceilings, before, err := c.readCeilings()
	if err != nil {
		return nil, nil, err
	}
	governed := map[string]bool{}
	for plugin := range ceilings {
		governed[plugin] = true
	}
	if given != nil {
		governed[replayPlugin] = true
	}
	for _, f := range []files{base, tree} {
		for name := range f {
			if path.Base(name) == mapName {
				governed[path.Dir(name)] = true
			}
		}
	}
	for _, plugin := range slices.Sorted(maps.Keys(governed)) {
		if err := c.plugin(plugin, ceilings, before, given); err != nil {
			return nil, nil, err
		}
	}
	if err := c.askers(); err != nil {
		return nil, nil, err
	}
	for _, m := range mechanics {
		if !m.blocks {
			continue
		}
		was := m.count(base)
		for place, items := range m.count(tree) {
			c.rise(m.name, place, was[place], items, len(items)-len(was[place]), func(i item) string { return m.advice }, "")
		}
	}
	c.imports()
	if err := c.complexity(); err != nil {
		return nil, nil, err
	}
	for _, a := range c.allowed {
		if !c.used[a.line] {
			c.fail(allowPath, a.line, fmt.Sprintf("%q lets nothing through. Remove the line", a.text))
		}
	}
	slices.SortFunc(c.problems, func(x, y item) int {
		return cmp.Or(cmp.Compare(x.file, y.file), cmp.Compare(x.line, y.line), cmp.Compare(x.text, y.text))
	})
	out := make([]string, len(c.problems))
	for i, p := range c.problems {
		out[i] = fmt.Sprintf("%s:%d: %s.", p.file, p.line, p.text)
	}
	return out, c.notes, nil
}

func (c *comparison) fail(file string, line int, text string) {
	c.problems = append(c.problems, item{file: file, line: line, text: text})
}

func (c *comparison) plugin(plugin string, ceilings, before map[string]int, given []byte) error {
	at := path.Join(plugin, mapName)
	src, err := parse(c.tree, plugin)
	if err != nil {
		return err
	}
	modules, err := mapOf(c.tree, plugin, given)
	if err != nil {
		return err
	}
	_, own := c.tree[at]
	older, err := mapOf(c.base, plugin, nil)
	if err != nil {
		older = nil
	}
	now := newCounter(plugin, src, modules, nil)
	c.problems = append(c.problems, now.pure()...)
	if modules == nil {
		if older != nil {
			c.fail(at, 1, "is gone. A plugin that has a map keeps it")
			return nil
		}
		c.notes = append(c.notes, "no map: "+plugin)
		return nil
	}
	if own {
		c.problems = append(c.problems, modules.check(plugin, src)...)
		c.noteMap(modules, older)
	}
	old, err := parse(c.base, plugin)
	if err != nil {
		return err
	}
	was := newCounter(plugin, old, modules, older)
	was.guess = true
	now.guess = !own
	fields, had := now.sectionFields(), was.sectionFields()
	for name, f := range had {
		if _, ok := fields[name]; !ok {
			fields[name] = f
		}
	}
	counted, basis := now.risky(fields), was.risky(fields)
	for _, check := range compared {
		items := counted[check]
		n := len(items) - len(basis[check])
		suffix := fmt.Sprintf("%s in %s: %d, %d in the base", check, plugin, len(items), len(basis[check]))
		advice := now.advice(was, check, at)
		if check == checkBag {
			ceiling, ok := ceilings[plugin]
			if !ok {
				continue
			}
			if limit, ok := before[plugin]; ok {
				ceiling = min(ceiling, limit)
			}
			n = min(n, len(items)-ceiling)
			suffix = fmt.Sprintf("such functions in %s: %d, the ceiling is %d", plugin, len(items), ceiling)
		}
		c.rise(check, plugin, basis[check], items, n, advice, suffix)
	}
	return nil
}

func (c *counter) advice(was *counter, check, at string) func(item) string {
	docs := fmt.Sprintf(" (%s, %s)", at, rulesDoc)
	return func(i item) string {
		owner, lead, put := i.owner, "", "Put"
		holder, name, _ := strings.Cut(i.key, ".")
		if (check == checkLoose || check == checkLocks) && c.inBags[holder] {
			most, users := c.newUsers(name, was)
			switch {
			case most != nil:
				owner, lead, put = most, "Most of its uses are in the module "+most.name+": ", "put"
			case len(users) > 0:
				owner, lead, put = nil, "It is used in "+strings.Join(users[:min(len(users), maxUsers)], ", ")+": ", "put"
			case slices.Contains(bags, holder):
				owner = nil
			}
		}
		pkg, place := "the package of the module that owns it", "the section or the package of the module that owns it"
		if owner != nil {
			pkg, place = owner.home(), owner.place()
		}
		switch check {
		case checkLoose:
			return lead + put + " it in " + place + docs
		case checkLocks:
			return lead + put + " the lock and the data it guards in " + pkg + docs
		case checkOutside:
			in := pkg
			_, field, _ := strings.Cut(i.key, " ")
			if file := c.keeper(field, owner); file != "" {
				in = file + " or in " + pkg
			}
			return fmt.Sprintf("Add an operation to the module %s, in %s, and call it here", owner.name, in) + docs
		default:
			return "Write it as a function over the facts it needs in " + pkg + ", or take one such function off" + docs
		}
	}
}

func (c *comparison) rise(check, place string, base, tree []item, n int, advice func(item) string, suffix string) {
	if n <= 0 {
		return
	}
	had := map[string]int{}
	for _, i := range base {
		had[i.key]++
	}
	var fresh []item
	for _, i := range tree {
		if had[i.key] > 0 {
			had[i.key]--
			continue
		}
		fresh = append(fresh, i)
	}
	for _, a := range c.allowed {
		if a.check != check || n <= 0 {
			continue
		}
		let := 0
		fresh = slices.DeleteFunc(fresh, func(i item) bool {
			ok := let < min(a.count, n) && (a.place == place || a.place == i.file)
			if ok {
				let++
			}
			return ok
		})
		if let > 0 {
			c.used[a.line] = true
			n -= let
		}
	}
	if n <= 0 {
		return
	}
	for at, i := range fresh {
		if at == maxListed {
			c.fail(i.file, i.line, fmt.Sprintf("%s and %d more of %s", i.text, len(fresh)-at-1, check))
			break
		}
		text := i.text + ". " + advice(i)
		if suffix != "" {
			text += " [" + suffix + "]"
		}
		c.fail(i.file, i.line, text)
	}
}

func (c *comparison) noteMap(now, older *moduleMap) {
	if older == nil {
		c.notes = append(c.notes, mapChanged+now.path+" is new")
		return
	}
	for _, m := range now.modules {
		if older.named(m.name) == nil {
			c.notes = append(c.notes, mapChanged+now.path+": new module "+m.name)
			continue
		}
		for _, section := range m.sections {
			if was := older.ofSection(section); was == nil || was.name != m.name {
				c.notes = append(c.notes, mapChanged+now.path+": section "+section+" goes to "+m.name)
			}
		}
	}
}

func (c *comparison) readAllowed() {
	spent := map[string]int{}
	for text := range strings.Lines(string(c.base[allowPath])) {
		spent[strings.TrimSpace(text)]++
	}
	known := slices.Clone(compared)
	for _, m := range mechanics {
		if m.blocks {
			known = append(known, m.name)
		}
	}
	line := 0
	for text := range strings.Lines(string(c.tree[allowPath])) {
		line++
		text = strings.TrimSpace(text)
		rule, why, _ := strings.Cut(text, "#")
		if strings.TrimSpace(rule) == "" {
			continue
		}
		if spent[text] > 0 {
			spent[text]--
			continue
		}
		parts := strings.Fields(rule)
		count := 0
		if len(parts) == 3 {
			count, _ = strconv.Atoi(parts[2])
		}
		if count < 1 || !strings.Contains(why, "yes:") {
			c.fail(allowPath, line, "write \"<check> <file or plugin> <count> # reason; yes: <who, where>\"")
			continue
		}
		if !slices.Contains(known, parts[0]) {
			c.fail(allowPath, line, fmt.Sprintf("no line lets %q through; the checks are %s", parts[0], strings.Join(known, ", ")))
			continue
		}
		c.allowed = append(c.allowed, allowance{check: parts[0], place: parts[1], count: count, line: line, text: text})
		c.notes = append(c.notes, mapChanged+allowPath+": "+text)
	}
}

func (c *comparison) readCeilings() (now, before map[string]int, err error) {
	if now, err = ceilingsOf(c.tree); err != nil {
		return nil, nil, err
	}
	if before, err = ceilingsOf(c.base); err != nil {
		return nil, nil, err
	}
	for _, plugin := range slices.Sorted(maps.Keys(before)) {
		if n, ok := now[plugin]; !ok || n > before[plugin] {
			c.fail(ceilingPath, 1, fmt.Sprintf("the ceiling of %s was %d and may only go down", plugin, before[plugin]))
		}
	}
	return now, before, nil
}

func ceilingsOf(f files) (map[string]int, error) {
	out := map[string]int{}
	for text := range strings.Lines(string(f[ceilingPath])) {
		parts := strings.Fields(text)
		if len(parts) == 0 {
			continue
		}
		n := 0
		if len(parts) == 2 {
			n, _ = strconv.Atoi(parts[1])
		}
		if n < 1 {
			return nil, fmt.Errorf("%s: write \"<plugin> <count>\", not %q", ceilingPath, strings.TrimSpace(text))
		}
		out[parts[0]] = n
	}
	return out, nil
}
