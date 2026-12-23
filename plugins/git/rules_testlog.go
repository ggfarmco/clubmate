package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"clubmate/plugins/internal/plural"
)

const (
	testReplyLimit = 8 << 10
	testNamesLimit = 1500
	testNameLimit  = 300
	testBlockFloor = 400
	testPartLimit  = 2 << 10
	testLineLimit  = 1000
	testsKept      = 20
	cutLine        = "…\n"
	hiddenBlocks   = "%s not shown"
)

var (
	failedTest     = regexp.MustCompile(`^--- FAIL: (\S+)`)
	gluedTest      = regexp.MustCompile(`^(\S.*)(--- FAIL: (\S+) \(\d+\.\d+s\))$`)
	failedSubtest  = regexp.MustCompile(`^\s+--- FAIL: (\S+)`)
	failedPackage  = regexp.MustCompile(`^FAIL\t(\S+)(?:.*(\[(?:build|setup) failed\]))?`)
	finishedPart   = regexp.MustCompile(`^(?:ok  \t|\?   \t|--- (?:PASS|SKIP): )`)
	resultLine     = regexp.MustCompile(`^(?:FAIL|PASS|exit status \d+)$`)
	buildHeader    = regexp.MustCompile(`^# (?:\S+|\S+ \[\S+\])$`)
	buildErrorLine = regexp.MustCompile(`^(?:\s|\S.*:\d+: |too many errors)`)
	crashLine      = regexp.MustCompile(`^(?:panic: |fatal error: |WARNING: DATA RACE)`)
)

type failedName struct {
	Package string `json:"package,omitempty"`
	Name    string `json:"name"`
}

type testLog struct {
	tests        []failedName
	packages     []string
	blocks       []*failBlock
	topTests     int
	otherBlocks  int
	moreTests    int
	morePackages int
	moreBlocks   int
	buildFailed  bool

	named      int
	inPackage  int
	parent     string
	parentKept bool
	pending    excerpt
	crash      bool
	current    *failBlock
	top        string
	build      *failBlock
}

type failBlock struct {
	before excerpt
	crash  bool
	marker string
	after  excerpt
	build  bool
}

func failureText(head string, log *testLog, last string, timedOut bool) string {
	head += "\n"
	room := testReplyLimit - len(head)
	if !log.failed() {
		return head + lastPart(last, room)
	}
	if timedOut {
		log.endWith(last)
	}
	return strings.TrimSuffix(head+log.output(room), "\n")
}

func (l *testLog) add(line string) {
	line = strings.ToValidUTF8(strings.TrimSuffix(line, "\r"), "")
	if m := failedTest.FindStringSubmatch(line); m != nil {
		l.openTest(line, m[1])
		return
	}
	if strings.Contains(line, "--- FAIL: ") {
		if m := gluedTest.FindStringSubmatch(line); m != nil {
			l.closeTest()
			l.pending.add(m[1])
			l.openTest(m[2], m[3])
			return
		}
	}
	if m := failedPackage.FindStringSubmatch(line); m != nil {
		l.closePackage(line, clip(m[1], testNameLimit), m[2])
		return
	}
	switch {
	case finishedPart.MatchString(line):
		l.closeTest()
		l.build = nil
		l.drop()
	case resultLine.MatchString(line):
		l.closeTest()
	case buildHeader.MatchString(line):
		l.openBuild(line)
	case l.build != nil && (l.build.after.empty() || buildErrorLine.MatchString(line)):
		l.build.after.add(line)
	default:
		l.build = nil
		l.addOutput(line)
	}
}

func (l *testLog) finish() {
	if !l.pending.empty() {
		l.keepOther(&failBlock{before: l.pending, crash: l.crash})
	}
	l.closeTest()
	l.drop()
}

func (l *testLog) endWith(last string) {
	var tail excerpt
	for line := range strings.Lines(last) {
		tail.add(strings.TrimSuffix(line, "\n"))
	}
	if n := len(l.blocks); n > 0 && l.blocks[n-1].marker == "" && !l.blocks[n-1].crash {
		l.blocks[n-1].before = tail
		return
	}
	l.keepOther(&failBlock{before: tail})
}

func (l *testLog) failed() bool {
	return l.topTests > 0 || len(l.packages) > 0
}

func (l *testLog) summary() string {
	var parts []string
	if len(l.tests) > 0 {
		parts = append(parts, "Failed tests: "+testNames(l.tests, l.moreTests)+".")
	}
	if len(l.packages) > 0 {
		parts = append(parts, "Failed packages: "+limitedNames(l.packages, l.morePackages)+".")
	}
	return strings.Join(parts, " ")
}

func (l *testLog) output(room int) string {
	blocks := slices.DeleteFunc(slices.Clone(l.blocks), func(b *failBlock) bool { return b.build && !l.buildFailed })
	room -= len("\n" + fmt.Sprintf(hiddenBlocks, plural.N(l.moreBlocks+len(blocks), "more block")))
	sizes := make([]int, len(blocks))
	for i, b := range blocks {
		sizes[i] = b.size() + 1
	}
	shares := blockShares(sizes, room)
	var out strings.Builder
	for i, share := range shares {
		out.WriteString("\n" + blocks[i].text(share-1))
	}
	if hidden := l.moreBlocks + len(blocks) - len(shares); hidden > 0 {
		out.WriteString("\n" + fmt.Sprintf(hiddenBlocks, plural.N(hidden, "more block")))
	}
	return out.String()
}

func (l *testLog) openTest(marker, name string) {
	l.closeTest()
	l.build = nil
	name = clip(name, testNameLimit)
	l.topTests++
	l.inPackage++
	l.current = &failBlock{before: l.pending, crash: l.crash, marker: clip(marker, testNameLimit) + "\n"}
	l.top = name
	l.drop()
	if l.topTests > testsKept {
		l.moreBlocks++
	} else {
		l.blocks = append(l.blocks, l.current)
	}
	l.addName(name)
}

func (l *testLog) closeTest() {
	l.current = nil
}

func (l *testLog) addName(name string) {
	child := l.parent != "" && strings.HasPrefix(name, l.parent+"/")
	l.parent = name
	if child {
		if l.parentKept {
			l.tests[len(l.tests)-1].Name = name
		}
		return
	}
	l.parentKept = len(l.tests) < testsKept
	if !l.parentKept {
		l.moreTests++
		return
	}
	l.tests = append(l.tests, failedName{Name: name})
}

func (l *testLog) closePackage(line, name, failure string) {
	l.closeTest()
	l.build = nil
	for i := range l.tests[l.named:] {
		l.tests[l.named+i].Package = name
	}
	if l.inPackage == 0 || l.crash {
		if len(l.packages) < testsKept {
			l.packages = append(l.packages, strings.TrimSpace(name+" "+failure))
		} else {
			l.morePackages++
		}
		if failure == "" || !l.pending.empty() {
			l.keepOther(&failBlock{before: l.pending, crash: l.crash, marker: clip(line, testNameLimit) + "\n"})
		}
	}
	l.buildFailed = l.buildFailed || failure != ""
	l.named, l.inPackage, l.parent = len(l.tests), 0, ""
	l.drop()
}

func (l *testLog) openBuild(line string) {
	l.closeTest()
	if l.build != nil && l.build.after.empty() && len(l.build.marker)+len(line) < testNameLimit {
		l.build.marker += line + "\n"
		return
	}
	l.build = &failBlock{marker: clip(line, testNameLimit) + "\n", build: true}
	l.keepOther(l.build)
}

func (l *testLog) addOutput(line string) {
	indented := line == "" || line[0] == ' ' || line[0] == '\t'
	if l.current != nil && !crashLine.MatchString(line) && (indented || strings.HasPrefix(l.top, "Example")) {
		l.current.after.add(line)
		if m := failedSubtest.FindStringSubmatch(line); m != nil && strings.HasPrefix(m[1], l.top+"/") {
			l.addName(clip(m[1], testNameLimit))
		}
		return
	}
	l.closeTest()
	if crashLine.MatchString(line) {
		l.drop()
		l.crash = true
	}
	l.pending.add(line)
}

func (l *testLog) keepOther(b *failBlock) {
	if l.otherBlocks++; l.otherBlocks > testsKept {
		if !b.build {
			l.moreBlocks++
		}
		return
	}
	l.blocks = append(l.blocks, b)
}

func (l *testLog) drop() {
	l.pending, l.crash = excerpt{}, false
}

func (b *failBlock) size() int {
	return len(b.before.text()) + len(b.marker) + len(b.after.text())
}

func (b *failBlock) text(limit int) string {
	if b.size() <= limit {
		return b.before.text() + b.marker + b.after.text()
	}
	before, after, room := b.before.text(), b.after.text(), limit-len(b.marker)
	if b.crash {
		share := min(len(before), max(room/2, room-len(after)))
		return bothEnds(before, share) + b.marker + bothEnds(after, room-share)
	}
	after = bothEnds(after, room)
	return lastPart(before, room-len(after)) + b.marker + after
}

type excerpt struct {
	head string
	tail []byte
	cut  bool
}

func (e *excerpt) add(line string) {
	line = clip(line, testLineLimit) + "\n"
	if len(e.tail) == 0 && len(e.head)+len(line) <= testPartLimit {
		e.head += line
		return
	}
	e.tail = append(e.tail, line...)
	if len(e.tail) > 4*testPartLimit {
		e.tail, e.cut = []byte(endOf(string(e.tail), testPartLimit)), true
	}
}

func (e *excerpt) empty() bool {
	return e.head == "" && len(e.tail) == 0
}

func (e *excerpt) text() string {
	if !e.cut && len(e.tail) <= testPartLimit {
		return e.head + string(e.tail)
	}
	return e.head + cutLine + endOf(string(e.tail), testPartLimit)
}

func blockShares(sizes []int, room int) []int {
	shown, used := 0, 0
	for _, size := range sizes {
		if used += min(size, testBlockFloor); used > room {
			break
		}
		shown++
	}
	shares := slices.Clone(sizes[:shown])
	order := make([]int, shown)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return sizes[a] - sizes[b] })
	for i, at := range order {
		shares[at] = min(sizes[at], room/(shown-i))
		room -= shares[at]
	}
	return shares
}

func topName(name string) string {
	top, _, _ := strings.Cut(name, "/")
	return top
}

func testNames(tests []failedName, more int) string {
	sizes := make([]int, len(tests))
	for i, test := range tests {
		sizes[i] = len(test.Name)
		if i == 0 || tests[i-1].Package != test.Package {
			sizes[i] += len(" ()") + len(test.Package)
		}
	}
	shown := fitting(sizes)
	names := make([]string, shown)
	for i, test := range tests[:shown] {
		names[i] = test.Name
		if test.Package != "" && (i == shown-1 || tests[i+1].Package != test.Package) {
			names[i] += " (" + test.Package + ")"
		}
	}
	return joinNames(names, more+len(tests)-shown)
}

func limitedNames(names []string, more int) string {
	sizes := make([]int, len(names))
	for i, name := range names {
		sizes[i] = len(name)
	}
	shown := fitting(sizes)
	return joinNames(names[:shown], more+len(names)-shown)
}

func fitting(sizes []int) int {
	used := 0
	for i, size := range sizes {
		if used += size + len(", "); used > testNamesLimit {
			return i
		}
	}
	return len(sizes)
}

func joinNames(names []string, more int) string {
	text := strings.Join(names, ", ")
	if more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}

func clip(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return strings.ToValidUTF8(s[:limit-len("…")], "") + "…"
}

func bothEnds(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	half := (limit - len(cutLine)) / 2
	if half <= 0 {
		return ""
	}
	start := startOf(s, half)
	return start + cutLine + endOf(s, limit-len(cutLine)-len(start))
}

func lastPart(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	if limit <= len(cutLine) {
		return ""
	}
	return cutLine + endOf(s, limit-len(cutLine))
}

func startOf(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	if i := strings.LastIndexByte(s[:limit], '\n'); i >= 0 {
		return s[:i+1]
	}
	return strings.ToValidUTF8(s[:limit-1], "") + "\n"
}

func endOf(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	from := len(s) - limit
	if i := strings.IndexByte(s[from-1:], '\n'); i >= 0 && from+i < len(s) {
		return s[from+i:]
	}
	return strings.ToValidUTF8(s[from:], "")
}
