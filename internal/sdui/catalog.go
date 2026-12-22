package sdui

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/id"
	"clubmate/pkg/sdui"
)

const (
	maxNodes     = 5000
	maxDepth     = 32
	maxActionLen = 64

	maxTableRows      = 1000
	maxTableColumns   = 32
	maxSparkValues    = 900
	minSparkHeight    = 8
	maxSparkHeight    = 200
	maxTreeSparkTotal = 100_000
	minLines          = 2
	maxLines          = 50

	maxGraphNodes = 16
	maxFlowCards  = 8
	maxGraphEdges = 32
	maxGraphMoves = 1000

	maxFlowMarkers = 8
	maxLaneActors  = 8
	maxStripRuns   = 200

	maxRouteSteps = 66
	maxStepVisits = 101
	maxTimeRows   = 8
	maxTimeParts  = 1000
	maxPathCards  = 8
	maxPathVisits = 301
	maxPathMarks  = 64

	maxPathLines   = 128
	maxPathAgents  = 65
	maxPathColumns = 8
	maxItemCells   = 4

	maxBoardColumns = 16
	maxBoardCards   = 100
)

var (
	actionPattern   = regexp.MustCompile(`^[a-z][a-zA-Z0-9.-]*$`)
	menuKeyPattern  = regexp.MustCompile(`^([a-z0-9]|cmd\+(delete|return))$`)
	shortcutPattern = regexp.MustCompile("^((cmd|ctrl|opt|shift)\\+){0,4}(return|tab|space|delete|esc|left|right|down|up|[a-z0-9=\\-\\[\\]';\\\\,/.`])$")
)

var ErrInvalidTree = errors.New("invalid sdui tree")

type propCheck func(c *validator, v any) error

type childRule struct {
	min, max int
	only     []string
	once     []string
}

type spec struct {
	required    []string
	props       map[string]propCheck
	children    childRule
	interactive bool
	version     int
	bind        map[string]sdui.ExprType
	prepare     func(c *validator, props map[string]any)
	check       func(c *validator, n sdui.Node) error
}

var (
	anyChildren = childRule{min: 0, max: -1}
	noChildren  = childRule{min: 0, max: 0}

	directions        = []string{"vertical", "horizontal"}
	textStyles        = []string{"body", "muted", "title", "strong", "mono", "block"}
	diffSigns         = []string{"-", "+", ""}
	alignments        = []string{"leading", "center", "trailing"}
	variants          = []string{"primary", "secondary", "ghost", "danger"}
	insets            = []string{"bar", "foot", "page", "hang"}
	settingsSections  = []string{sdui.SectionMain, sdui.SectionGroup}
	buttonSides       = []string{"end"}
	clientActions     = []string{"hideChat", "hideSplit", "pairDevice"}
	buttonOpens       = []string{"session"}
	menuClientActions = []string{"switchBranch", "newWorktree", "addFolder", "quitNvim"}
	toggleStyles      = []string{"switch", "checkbox"}
	choiceStyles      = []string{"radio", "check"}

	reservedKeys = []string{"esc", "return", "tab"}
	badgeTones   = []string{"neutral", "accent", "success", "warning", "danger"}
	detailTones  = append(slices.Clone(badgeTones), "plain")
	titleTones   = []string{"caption", "accent"}

	toolOfferStates = []string{"offered", "taken", "used", "gone"}

	itemFields = map[string]propCheck{
		"id": uniqueItemID, "label": isString, "detail": isString, "icon": isString, "badge": isString, "menu": listOf(menuEntryCheck),
		"truncate": oneOf(truncates), "tone": oneOf(badgeTones), "shortcut": shortcutCheck, "caption": isString, "section": isBool,
		"disabled": isBool, "faint": isBool, "footer": isString, "activity": isString, "dot": oneOf(badgeTones),
		"lead": isString, "excerpt": isString, "strong": isBool, "under": isBool,
		"cells": maxLen(maxItemCells, listOf(objectCheck([]string{"text"}, map[string]propCheck{"text": isString, "detail": isString, "tone": oneOf(badgeTones)}))),
		"grid":  gridCheck,
	}
	itemRequired = []string{"id", "label"}
	gridFields   = map[string]propCheck{
		"column": number(func(n float64) bool { return n == 0 || n == 1 || n == 2 }, "0, 1 or 2"), "label": isString, "detail": isString, "lead": isString, "change": isString, "still": isBool, "wide": isBool,
		"now": listOf(objectCheck([]string{"text"}, map[string]propCheck{"text": isString, "detail": isString, "icon": isString, "tone": oneOf(badgeTones)})),
	}

	messageRoles     = []string{"user", "agent", "thought"}
	sessionStatuses  = []string{"running", "waiting", "asks", "asksParent", "review", "done", "idle", "error", "closed", "childrenRunning", "childrenWaiting"}
	planStatuses     = []string{"pending", "in_progress", "completed"}
	toolKinds        = []string{"read", "edit", "delete", "move", "search", "execute", "think", "agent", "fetch", "switch_mode", "other"}
	toolStatuses     = []string{"pending", "in_progress", "completed", "failed", "cancelled"}
	toolFormats      = []string{"diff", "text", "terminal"}
	permissionKinds  = []string{"allow_once", "allow_always", "reject_once", "reject_always"}
	attachSources    = []string{"file", "selection"}
	attachmentKinds  = []string{"file", "selection", "image", "review", "page"}
	attachmentFields = map[string]propCheck{"id": uniqueItemID, "kind": oneOf(attachmentKinds), "path": isString, "startLine": countNumber, "endLine": countNumber, "context": isBool, "removable": isBool}
	listFilterCheck  = objectCheck(nil, map[string]propCheck{"placeholder": isString, "minRows": countNumber})
	listCreateCheck  = objectCheck([]string{"action", "label", "empty"}, map[string]propCheck{"action": actionCheck, "label": isString, "empty": isString, "hint": isString, "footer": isString})
	popoverKeys      = []string{"tab", "shift+tab", "esc", "cmd+return"}
	attachmentsCheck = listOf(objectCheck([]string{"kind", "path"}, attachmentFields))

	docCardKinds  = []string{"markdown", "mermaid", "artifact"}
	docCardFields = map[string]propCheck{"path": nonEmptyString, "kind": oneOf(docCardKinds), "title": isString, "rel": isString, "presented": isBool}
	docCardsCheck = listOf(objectCheck([]string{"path", "kind", "title", "rel"}, docCardFields))

	gateGroupCheck   = objectCheck([]string{"title"}, map[string]propCheck{"title": isString, "findings": listOf(isString), "deferred": listOf(isString)})
	gateMessageCheck = objectCheck([]string{"groups"}, map[string]propCheck{"groups": listOf(gateGroupCheck), "tail": isString, "titleTone": oneOf(titleTones)})

	imageRefFields = map[string]propCheck{"path": nonEmptyString, "rel": isString, "width": countNumber, "height": countNumber}
	imageRefsCheck = listOf(objectCheck([]string{"path", "rel"}, imageRefFields))

	documentSizes = []string{"fill", "fit"}
	documentKinds = []string{"markdown", "artifact", "ask"}

	asideStates  = []string{"open", "thinking", "asks", "sent"}
	columnAligns = []string{"left", "right"}
	truncates    = []string{"tail", "middle", "head"}
	cellTones    = []string{"", "ok", "warn", "danger"}

	anyNumber      = number(func(float64) bool { return true }, "a number")
	unitNumber     = number(func(n float64) bool { return n >= 0 && n <= 1 }, "a number within 0…1")
	nonNegative    = number(func(n float64) bool { return n >= 0 }, "a non-negative number")
	positive       = number(func(n float64) bool { return n > 0 }, "a positive number")
	linesNumber    = number(func(n float64) bool { return n >= minLines && n <= maxLines && n == math.Trunc(n) }, fmt.Sprintf("an integer within %d…%d", minLines, maxLines))
	textLines      = number(func(n float64) bool { return n >= 1 && n <= maxLines && n == math.Trunc(n) }, fmt.Sprintf("an integer within 1…%d", maxLines))
	countNumber    = number(func(n float64) bool { return n >= 0 && n == math.Trunc(n) }, "a non-negative integer")
	priorityNumber = number(func(n float64) bool { return n >= 0 && n <= maxTableColumns && n == math.Trunc(n) }, fmt.Sprintf("an integer within 0…%d", maxTableColumns))
	depthNumber    = number(func(n float64) bool { return n >= 0 && n <= maxDepth && n == math.Trunc(n) }, fmt.Sprintf("an integer within 0…%d", maxDepth))
	causeNumber    = number(func(n float64) bool { return n >= -1 && n == math.Trunc(n) }, "an integer ≥ -1")
	rowNumber      = number(func(n float64) bool { return n >= 1 && n <= 9 && n == math.Trunc(n) }, "an integer within 1…9")

	graphStates = []string{"taken", "last", "never", "plain"}
	graphKinds  = []string{"agent", "check", "action"}
	edgeStates  = []string{"taken", "last", "never", "plain", "held"}
	graphOut    = objectCheck([]string{"id", "label", "state"}, map[string]propCheck{
		"id": nonEmptyString, "label": isString, "count": countNumber, "state": oneOf(graphStates), "end": isBool,
	})
	graphNode = objectCheck([]string{"id", "label", "state", "outs"}, map[string]propCheck{
		"id": uniqueItemID, "label": isString, "state": isString, "tone": oneOf(badgeTones), "icon": isString,
		"attention": isBool, "pending": isBool, "start": isBool, "tooltip": isString, "outs": listOf(graphOut),
		"kind": oneOf(graphKinds), "kindLabel": isString, "detail": isString, "command": isString, "since": timeString, "timeout": countNumber, "tag": isString,
	})
	graphEdge = objectCheck([]string{"from", "out", "to", "state"}, map[string]propCheck{
		"from": nonEmptyString, "out": nonEmptyString, "to": nonEmptyString, "state": oneOf(edgeStates), "ref": nonEmptyString, "tooltip": isString, "label": isString,
	})

	flowStates = []string{"taken", "last", "never", "plain", "selected", "dim", "ghost"}
	flowOut    = objectCheck([]string{"id", "label", "state"}, map[string]propCheck{
		"id": nonEmptyString, "label": isString, "count": countNumber, "state": oneOf(flowStates),
	})
	flowCard = objectCheck([]string{"id", "label", "outs"}, map[string]propCheck{
		"id": uniqueItemID, "label": isString, "state": isString, "tone": oneOf(badgeTones), "icon": isString,
		"attention": isBool, "pending": isBool, "ghost": isBool, "tooltip": isString, "outs": listOf(flowOut),
	})
	markerKinds = []string{"start", "end", "schedule", "inbox", "session", "runs"}
	flowMarker  = objectCheck([]string{"id", "kind"}, map[string]propCheck{
		"id": uniqueItemID, "kind": oneOf(markerKinds), "label": isString, "reached": isBool,
	})
	flowEdge = objectCheck([]string{"from", "to", "state"}, map[string]propCheck{
		"from": nonEmptyString, "out": nonEmptyString, "to": nonEmptyString, "state": oneOf(flowStates), "ref": nonEmptyString, "tooltip": isString, "label": isString,
	})

	laneActor = objectCheck([]string{"id", "label"}, map[string]propCheck{
		"id": uniqueItemID, "label": isString, "icon": isString, "tone": oneOf(badgeTones),
	})
	laneMove = objectCheck([]string{"actor", "cause", "tooltip"}, map[string]propCheck{
		"actor": nonEmptyString, "cause": causeNumber, "label": isString, "tooltip": isString,
		"current": isBool, "last": isBool, "user": isBool, "tone": oneOf(badgeTones), "ref": nonEmptyString, "time": isString,
	})

	runStatuses = []string{"ok", "failed", "missed", "running", "ignored"}
	stripRun    = objectCheck([]string{"at", "status"}, map[string]propCheck{
		"at": timeString, "status": oneOf(runStatuses), "tooltip": isString, "ref": nonEmptyString,
	})
	routeStep = objectCheck([]string{"id", "label", "state"}, map[string]propCheck{
		"id": uniqueItemID, "label": nonEmptyString, "role": isString, "state": oneOf(sdui.StepStates), "note": isString, "back": isString, "gate": isString,
		"time": isString, "count": isString, "split": isString, "fold": isString,
		"parts": maxLen(maxTimeRows, arrayOf(timeLine)), "tail": maxLen(maxTimeRows, arrayOf(timeLine)),
		"visits": maxLen(maxStepVisits, arrayOf(objectCheck([]string{"span"}, map[string]propCheck{"span": nonEmptyString, "value": isString, "split": isString, "spend": isString, "share": isString}))),
		"spend":  isString, "share": isString, "usage": isString, "plain": isBool,
	})

	timeLine     = objectCheck([]string{"label"}, map[string]propCheck{"label": nonEmptyString, "value": isString, "spend": isString, "share": isString})
	share        = number(func(n float64) bool { return n >= 0 && n <= 1 }, "a number within 0…1")
	timeSegments = maxLen(maxTimeParts, arrayOf(objectCheck([]string{"from", "to", "shape"}, map[string]propCheck{"from": share, "to": share, "shape": oneOf(sdui.TimeShapes)})))
	timeRow      = objectCheck([]string{"shape", "label"}, map[string]propCheck{"shape": oneOf(sdui.TimeShapes), "label": nonEmptyString, "value": isString, "detail": isString, "bar": share, "amount": isString})

	pathRow   = objectCheck([]string{"id", "label"}, map[string]propCheck{"id": uniqueItemID, "label": nonEmptyString})
	pathTick  = objectCheck([]string{"at", "label"}, map[string]propCheck{"at": share, "label": nonEmptyString, "main": isBool})
	pathCut   = objectCheck([]string{"from", "to", "value"}, map[string]propCheck{"from": share, "to": share, "value": nonEmptyString, "span": isString, "note": isString})
	pathKey   = objectCheck([]string{"shape", "label"}, map[string]propCheck{"shape": oneOf(sdui.LegendShapes), "label": nonEmptyString})
	pathVisit = objectCheck([]string{"row", "from", "to", "title", "span", "value"}, map[string]propCheck{
		"row": countNumber, "from": share, "to": share, "parts": timeSegments, "back": isBool, "open": isBool,
		"title": nonEmptyString, "span": isString, "value": isString, "split": isString, "spend": isString, "share": isString,
	})
	pathSide = objectCheck([]string{"title", "rows"}, map[string]propCheck{
		"title": nonEmptyString,
		"rows":  maxLen(maxRouteSteps+1, arrayOf(objectCheck([]string{"row", "bar", "value"}, map[string]propCheck{"row": countNumber, "count": isString, "bar": share, "value": isString, "main": isBool}))),
	})
	pathLine = objectCheck([]string{"id", "kind", "title"}, map[string]propCheck{
		"id": uniqueItemID, "kind": oneOf(sdui.PathLineKinds), "tag": isString, "title": nonEmptyString, "time": isString, "waited": isString,
		"shares": maxLen(maxPathColumns, arrayOf(isString)), "note": isString, "bar": share, "amount": isString, "detail": isString, "split": isString,
		"activity": isString, "early": isBool,
	})
	pathTable = objectCheck([]string{"columns", "lines"}, map[string]propCheck{
		"columns": maxLen(maxPathColumns, arrayOf(isString)), "lines": maxLen(maxPathLines, listOf(pathLine)), "early": isString,
	})
	pathSummary = objectCheck([]string{"title"}, map[string]propCheck{
		"title": nonEmptyString, "span": isString, "note": isString, "rows": maxLen(maxTimeRows, arrayOf(timeRow)), "foot": timeLine, "activity": isString,
	})
	pathAgents = objectCheck([]string{"title", "rows"}, map[string]propCheck{
		"title": nonEmptyString, "line": isString, "head": isString,
		"rows": maxLen(maxPathAgents, arrayOf(objectCheck([]string{"label", "bar", "value"}, map[string]propCheck{"label": nonEmptyString, "count": isString, "bar": share, "value": isString}))),
	})
	pathPeriod = objectCheck([]string{"value", "options", "action"}, map[string]propCheck{"value": isString, "options": maxLen(maxTimeRows, arrayOf(optionCheck)), "action": actionCheck})
	pathCard   = objectCheck([]string{"id", "tag", "title", "total", "visits"}, map[string]propCheck{
		"id": uniqueItemID, "tag": nonEmptyString, "title": isString, "total": isString, "detail": isString, "activity": isString,
		"lane": countNumber, "lanes": countNumber, "visits": maxLen(maxPathVisits, arrayOf(pathVisit)),
		"sums": maxLen(maxRouteSteps, arrayOf(objectCheck([]string{"row", "value"}, map[string]propCheck{"row": countNumber, "value": isString, "detail": isString, "spend": isString, "share": isString, "tail": maxLen(maxTimeRows, arrayOf(timeLine))}))),
		"note": isString, "side": pathSide,
		"end": objectCheck([]string{"row", "at"}, map[string]propCheck{"row": countNumber, "at": share}),
	})
	boardTones = []string{"neutral", "warning", "danger"}
	boardDots  = []string{"done", "here", "ahead", "skipped"}
	boardGroup = objectCheck([]string{"id", "title"}, map[string]propCheck{"id": uniqueItemID, "title": isString, "count": countNumber, "queued": countNumber})
	boardChip  = objectCheck([]string{"who"}, map[string]propCheck{"who": isString, "deadline": timeString, "paused": isBool, "left": countNumber, "waitsForLimit": timeString})
	boardCard  = objectCheck([]string{"id", "title", "state"}, map[string]propCheck{
		"id": uniqueItemID, "number": countNumber, "title": nonEmptyString, "state": isString, "tone": oneOf(boardTones), "fallback": boardChip,
		"marks": arrayOf(isString), "dots": arrayOf(oneOf(boardDots)), "group": isString, "activity": isString, "note": isString,
	})
	pausedSpan = objectCheck([]string{"from"}, map[string]propCheck{"from": timeString, "to": timeString})
	graphMove  = objectCheck([]string{"node", "cause", "tooltip"}, map[string]propCheck{
		"node": nonEmptyString, "cause": causeNumber, "label": isString, "tooltip": isString, "out": isString,
		"current": isBool, "user": isBool, "last": isBool, "end": nonEmptyString,
		"bar": nonEmptyString, "tone": oneOf(badgeTones), "round": countNumber, "pending": isBool,
	})

	sparkValues = maxLen(maxSparkValues, sparkBudget(arrayOf(anyNumber)))
	sparkFields = map[string]propCheck{"values": sparkValues, "max": positive}
	sparkHeight = number(func(n float64) bool { return n >= minSparkHeight && n <= maxSparkHeight }, fmt.Sprintf("a number within %d…%d", minSparkHeight, maxSparkHeight))

	catalog = completeCatalog(map[string]spec{
		"stack":   {required: []string{"direction"}, props: map[string]propCheck{"direction": oneOf(directions), "align": oneOf(alignments), "gap": nonNegative, "inset": oneOf(insets), "notes": isBool, "twoRows": isBool, "footer": isString, "section": oneOf(settingsSections), "title": isString, "summary": isString, "keywords": isString}, children: anyChildren},
		"split":   {required: []string{"direction"}, props: map[string]propCheck{"direction": oneOf(directions), "aside": isBool}, children: childRule{min: 2, max: 4}},
		"scroll":  {props: map[string]propCheck{"fit": isBool}, children: childRule{min: 1, max: 1}},
		"spacer":  {children: noChildren},
		"divider": {children: noChildren},
		"tabs": {
			required:    []string{"items", "selected"},
			props:       map[string]propCheck{"items": listOf(itemCheck), "selected": isString, "segmented": isBool, "action": actionCheck},
			children:    noChildren,
			interactive: true,
		},
		"list": {
			required:    []string{"items"},
			props:       withWindow(map[string]propCheck{"items": listOf(itemCheck), "selected": isString, "action": actionCheck, "focus": isString, "filter": listFilterCheck, "query": isString, "create": listCreateCheck, "pickLocal": isBool, "marked": isString}),
			children:    noChildren,
			interactive: true,
		},
		"tree": {
			required:    []string{"items"},
			props:       withWindow(map[string]propCheck{"items": listOf(treeItemCheck), "selected": isString, "action": actionCheck, "dock": listOf(treeDockCheck), "hold": isString, "inboxCap": countNumber, "pickLocal": isBool}),
			children:    noChildren,
			interactive: true,
		},
		"table": {
			required: []string{"columns", "rows"},
			props: withWindow(map[string]propCheck{
				"columns":  maxLen(maxTableColumns, listOf(columnCheck)),
				"rows":     maxLen(maxTableRows, listOf(tableRowCheck)),
				"selected": isString,
				"sort":     sortCheck,
				"action":   actionCheck,
			}),
			children:    noChildren,
			interactive: true,
			prepare:     func(c *validator, props map[string]any) { c.columns, _ = props["columns"].([]any) },
		},
		"sparkline": {
			required: []string{"values", "max"},
			props:    map[string]propCheck{"values": sparkValues, "max": positive, "height": sparkHeight},
			children: noChildren,
		},
		"text":     {required: []string{"text"}, props: map[string]propCheck{"text": isString, "style": oneOf(textStyles), "lines": textLines, "tone": oneOf(badgeTones), "short": isString, "truncate": oneOf(truncates), "timer": timerCheck}, children: noChildren},
		"badge":    {required: []string{"text"}, props: map[string]propCheck{"text": isString, "tone": oneOf(badgeTones), "outline": isBool}, children: noChildren},
		"icon":     {required: []string{"name"}, props: map[string]propCheck{"name": isString, "tone": oneOf(badgeTones)}, children: noChildren},
		"markdown": {required: []string{"text"}, props: map[string]propCheck{"text": isString, "lines": textLines}, children: noChildren},
		"document": {
			required:    []string{"html"},
			props:       map[string]propCheck{"html": isString, "path": isString, "rev": countNumber, "size": oneOf(documentSizes), "anchor": isString, "anchorRev": countNumber, "kind": oneOf(documentKinds), "ask": isString, "action": actionCheck},
			children:    noChildren,
			interactive: true,
			check:       documentCheck,
		},
		"button": {
			required:    []string{"label"},
			props:       map[string]propCheck{"label": isString, "icon": isString, "confirm": isString, "confirmMessage": isString, "action": actionCheck, "variant": oneOf(variants), "disabled": isBool, "shortcut": shortcutCheck, "altShortcut": shortcutCheck, "hint": isString, "loading": isString, "iconOnly": isBool, "keyCap": isBool, "fill": isBool, "clientAction": oneOf(clientActions), "copy": isString, "overflow": isBool, "withForm": isBool, "pill": isBool, "corner": isBool, "detail": isString, "detailTone": oneOf(badgeTones), "open": isBool, "cursorOf": isString, "yieldsToText": isBool, "opens": oneOf(buttonOpens), "rest": isBool, "side": oneOf(buttonSides), "help": isString},
			children:    childRule{min: 0, max: 1, only: []string{"form"}},
			interactive: true,
		},
		"textField": {
			props:       map[string]propCheck{"value": isString, "placeholder": isString, "lines": linesNumber, "error": isString, "action": actionCheck, "live": isBool, "drop": isBool, "mono": isBool, "secure": isBool, "plain": isBool},
			children:    noChildren,
			interactive: true,
		},
		"radio":  {required: []string{"value", "on"}, props: map[string]propCheck{"value": isString, "on": isBool, "label": isString, "disabled": isBool, "action": actionCheck}, children: anyChildren, interactive: true},
		"toggle": {required: []string{"value"}, props: map[string]propCheck{"value": isBool, "action": actionCheck, "label": isString, "style": oneOf(toggleStyles), "disabled": isBool}, children: noChildren, interactive: true},
		"progress": {
			required: []string{"value", "total"},
			props:    map[string]propCheck{"value": countNumber, "total": countNumber, "tone": oneOf(badgeTones), "countdown": objectCheck([]string{"until", "total"}, map[string]propCheck{"until": countNumber, "total": countNumber})},
			children: noChildren,
		},
		"select": {
			required:    []string{"options"},
			props:       map[string]propCheck{"options": listOf(optionCheck), "value": isString, "error": isString, "shortcut": shortcutCheck, "segmented": isBool, "action": actionCheck, "plain": isBool},
			children:    noChildren,
			interactive: true,
		},
		"choice": {
			required:    []string{"style", "options"},
			props:       map[string]propCheck{"style": oneOf(choiceStyles), "title": isString, "text": isString, "quote": isString, "note": isString, "summary": isString, "cursor": isString, "openAction": actionCheck, "asideAction": actionCheck, "number": countNumber, "open": isBool, "pinned": isBool, "options": listOf(choiceOptionCheck), "other": choiceOtherCheck, "action": actionCheck},
			children:    noChildren,
			interactive: true,
		},
		"form":    {props: map[string]propCheck{"action": actionCheck, "autosave": isBool, "sheet": isBool, "dock": isBool, "accordion": isBool, "needsAny": arrayOf(isString), "headerAction": headerActionCheck, "keys": arrayOf(oneOf(popoverKeys))}, children: anyChildren, interactive: true},
		"keys":    {required: []string{"keys"}, props: map[string]propCheck{"keys": arrayOf(isString), "pane": isBool, "action": actionCheck, "hints": isString}, children: childRule{min: 1, max: 1}, interactive: true},
		"surface": {required: []string{"sessionId"}, props: map[string]propCheck{"sessionId": sessionIDCheck}, children: noChildren},
		"webview": {required: []string{"key", "url"}, props: map[string]propCheck{"key": isString, "url": loopbackURL, "rev": countNumber}, children: noChildren},
		"header": {
			required: []string{"title"},
			props: map[string]propCheck{
				"title": isString, "icon": isString, "meta": isString, "badges": listOf(headerBadgeCheck),
				"status": oneOf(sessionStatuses), "statusTone": oneOf(badgeTones), "segments": listOf(isString),
				"field": nonEmptyString, "error": isString, "inline": isBool,
				"details":  listOf(objectCheck([]string{"label", "value"}, map[string]propCheck{"label": isString, "value": isString})),
				"compact":  isBool,
				"sessions": listOf(objectCheck([]string{"id", "label"}, map[string]propCheck{"id": nonEmptyString, "label": isString, "icon": isString, "tone": oneOf(badgeTones)})), "sessionsAction": actionCheck, "sessionsNew": actionCheck,
				"docs": objectCheck([]string{"id", "action", "label", "items"}, map[string]propCheck{
					"id": nonEmptyString, "action": actionCheck, "label": isString, "help": isString,
					"items": listOf(objectCheck([]string{"label", "value"}, map[string]propCheck{"label": isString, "value": isString, "help": isString})),
				}),
				"context": objectCheck([]string{"fill"}, map[string]propCheck{"fill": countNumber, "tone": oneOf(badgeTones)}),
				"back":    objectCheck([]string{"id", "label", "action"}, map[string]propCheck{"id": nonEmptyString, "label": nonEmptyString, "action": actionCheck}),
				"large":   isBool, "keys": isString, "keysShort": isString,
				"state": objectCheck([]string{"place"}, map[string]propCheck{"place": nonEmptyString, "text": isString, "tone": oneOf(badgeTones)}),
			},
			children: childRule{min: 0, max: 9, only: []string{"button", "textField", "guide.strip", "tabs"}, once: []string{"textField", "guide.strip", "tabs"}},
		},
		"empty": {
			required: []string{"text"},
			props:    map[string]propCheck{"text": isString, "title": isString, "icon": isString, "hint": isString, "note": isString, "noteSection": isString, "center": isBool},
			children: childRule{min: 0, max: 3, only: []string{"button", "flow", "form", "stack"}, once: []string{"button", "flow", "form", "stack"}},
		},

		"toolOffer": {
			required: []string{"offer", "session", "state", "text"},
			props: map[string]propCheck{
				"offer": isString, "session": isString, "state": oneOf(toolOfferStates), "icon": isString, "header": isString, "text": isString,
				"detail": isString, "button": isString, "tone": isString, "word": isString, "until": isString, "browser": isBool,
			},
			children:    noChildren,
			interactive: true,
		},
		"offer": {
			required: []string{"text"},
			props:    map[string]propCheck{"text": isString, "icon": isString},
			children: childRule{min: 1, max: 2, only: []string{"button"}},
		},
		"transcript": {props: withWindow(map[string]propCheck{"center": isBool, "anchor": isString, "anchorRev": countNumber, "asideAction": actionCheck}), children: anyChildren},
		"message": {
			required: []string{"role", "text"},
			props:    map[string]propCheck{"role": oneOf(messageRoles), "text": isString, "attachments": attachmentsCheck, "from": isString, "seconds": countNumber, "open": isBool, "heard": isString, "spoken": isBool, "docLinks": stringMap, "docCards": docCardsCheck, "images": imageRefsCheck, "imageLinks": stringMap, "codeLinks": codeLinksCheck, "taskLinks": stringMap, "cardLinks": cardLinksCheck, "sending": isBool, "at": timeString, "gate": gateMessageCheck, "rewind": countNumber, "handoff": objectCheck(nil, map[string]propCheck{"to": isString})},
			children: noChildren,
		},
		"plan": {required: []string{"entries"}, props: map[string]propCheck{"entries": listOf(planEntryCheck)}, children: noChildren},
		"toolCard": {
			required: []string{"kind", "title"},
			props: map[string]propCheck{
				"kind": oneOf(toolKinds), "title": isString, "status": oneOf(toolStatuses), "body": toolBodyCheck,
				"truncated": isBool, "standalone": isBool, "statusWord": isString, "statusIcon": isString, "statusLine": isString, "slotWait": isString,
				"group": isString, "groupSummary": objectCheck([]string{"count", "text"}, map[string]propCheck{"count": countNumber, "text": isString, "failed": countNumber}),
				"slotHeld": objectCheck([]string{"title"}, map[string]propCheck{"title": isString, "session": isString, "rest": isString}), "actions": listOf(cardActionCheck),
			},
			children:    noChildren,
			interactive: true,
		},
		"crumb": {required: []string{"parts", "leaf"}, props: map[string]propCheck{"parts": listOf(isString), "leaf": isString, "icon": isString, "note": isString}, children: childRule{max: 2, only: []string{"button"}}},
		"diffLines": {
			required: []string{"lines"},
			props:    map[string]propCheck{"lines": arrayOf(objectCheck([]string{"sign", "text"}, map[string]propCheck{"sign": oneOf(diffSigns), "text": isString})), "fold": isBool},
			children: noChildren,
		},
		"card": {props: map[string]propCheck{"tone": oneOf(badgeTones), "icon": isString, "rows": isBool}, children: childRule{min: 1, max: -1}},
		"sheet": {
			required:    []string{"title", "cancel"},
			props:       map[string]propCheck{"title": isString, "icon": isString, "tone": oneOf(badgeTones), "cancel": actionCheck, "note": isString, "noteTone": oneOf(badgeTones)},
			children:    childRule{min: 1, max: -1},
			interactive: true,
			check:       sheetCheck,
		},
		"impact": {required: []string{"rows"}, props: map[string]propCheck{"rows": listOf(impactRowCheck)}, children: childRule{min: 0, max: -1, only: []string{"stack"}}},
		"request.connectRepo": {
			required: []string{"request", "title", "connect", "repos"},
			props: map[string]propCheck{
				"request": isString, "title": isString, "caption": isString, "connect": isString, "effect": isString, "effects": listOf(connectEffectCheck),
				"hint": isString, "declined": isString, "more": isString, "seen": isString, "repos": listOf(connectRepoCheck), "dock": isBool, "action": actionCheck,
			},
			children:    noChildren,
			interactive: true,
		},
		"request.quiz": {
			required: []string{"request", "type", "state", "title", "question"},
			props: map[string]propCheck{
				"request": isString, "type": oneOf(quizTypes), "state": oneOf(quizStates), "title": isString, "question": isString, "step": isString, "hint": isString, "concept": isString,
				"excerpt": quizExcerptCheck, "options": arrayOf(quizOptionCheck), "confidence": quizConfidenceCheck, "reveal": quizRevealCheck, "labels": quizLabelsCheck, "dock": isBool, "action": actionCheck,
			},
			children:    noChildren,
			interactive: true,
		},
		"guide.step": {
			required: []string{"step", "label"},
			props:    map[string]propCheck{"step": isString, "label": isString, "node": isString},
			children: noChildren,
		},
		"guide.steps": {
			required: []string{"session", "step", "actions"},
			props: map[string]propCheck{
				"session": isString, "step": isString, "actions": arrayOf(stepActionCheck), "pressed": oneOf(stepActions), "aside": stepAsideCheck, "action": actionCheck,
			},
			children:    noChildren,
			interactive: true,
		},
		"guide.tour":  tourSpec,
		"guide.strip": tourSpec,
		"request.land": {
			required: []string{"request", "title", "name", "options"},
			props: map[string]propCheck{
				"request": isString, "title": isString, "caption": isString, "name": isString, "detail": isString, "rule": isString, "hint": isString, "confirm": isString,
				"question": isString, "gate": isBool, "options": listOf(permissionOptionCheck), "dock": isBool, "action": actionCheck,
			},
			children:    noChildren,
			interactive: true,
		},
		"permissionCard": {
			required: []string{"request", "text", "options"},
			props: map[string]propCheck{
				"request": isString, "text": isString, "title": isString, "command": isString, "caption": isString, "session": isString,
				"options": listOf(permissionOptionCheck), "outcome": isString, "note": isString, "action": actionCheck,
			},
			children:    noChildren,
			interactive: true,
		},
		"repos": {
			required: []string{"title", "rows", "action", "rowAction"},
			props: map[string]propCheck{
				"title": isString, "summary": listOf(reposSegmentCheck), "branch": isString, "branchNote": isString, "columns": arrayOf(isString),
				"rows": listOf(reposRowCheck), "footer": isString, "footerAction": isString, "hint": isString, "foldKey": isString, "collapsed": isBool, "action": actionCheck, "rowAction": actionCheck,
			},
			children:    childRule{min: 0, max: -1, only: []string{"stack"}},
			interactive: true,
		},
		"graph": {
			required: []string{"nodes", "edges"},
			props: map[string]propCheck{
				"nodes":   maxLen(maxGraphNodes, listOf(graphNode)),
				"edges":   maxLen(maxGraphEdges, listOf(graphEdge)),
				"moves":   maxLen(maxGraphMoves, listOf(graphMove)),
				"reached": isBool,
				"static":  isBool,
				"fill":    isBool, "full": isBool, "fullBack": isString,
			},
			children:    childRule{min: 0, max: 3},
			interactive: true,
		},
		"route": {
			required:    []string{"steps"},
			props:       map[string]propCheck{"title": isString, "columns": maxLen(maxPathColumns, arrayOf(isString)), "steps": maxLen(maxRouteSteps, listOf(routeStep))},
			children:    noChildren,
			interactive: true,
			check:       swappedCheck,
		},
		"timebar": {
			required:    []string{"title", "segments", "rows"},
			props:       map[string]propCheck{"title": nonEmptyString, "span": isString, "segments": timeSegments, "rows": maxLen(maxTimeRows, arrayOf(timeRow)), "note": isString, "foot": timeLine},
			children:    noChildren,
			interactive: true,
			check:       swappedCheck,
		},
		"cardpaths": {
			required: []string{"title", "steps", "cards"},
			props: map[string]propCheck{
				"title": nonEmptyString, "count": isString, "span": isString,
				"steps":  maxLen(maxRouteSteps, listOf(pathRow)),
				"ticks":  maxLen(maxPathMarks, arrayOf(pathTick)),
				"cuts":   maxLen(maxPathMarks, arrayOf(pathCut)),
				"legend": maxLen(maxTimeRows, arrayOf(pathKey)),
				"cards":  maxLen(maxPathCards, listOf(pathCard)),
				"period": pathPeriod, "week": isString, "summary": pathSummary, "table": pathTable, "notes": maxLen(maxTimeRows, arrayOf(isString)),
				"repeat": isString, "largest": isString, "agents": pathAgents, "caption": timeLine, "side": pathSide, "tail": isString,
			},
			children:    noChildren,
			interactive: true,
			check:       swappedCheck,
		},
		"flow": {
			required: []string{"cards", "edges"},
			props: map[string]propCheck{
				"cards":   maxLen(maxFlowCards, listOf(flowCard)),
				"markers": maxLen(maxFlowMarkers, listOf(flowMarker)),
				"edges":   maxLen(maxGraphEdges, listOf(flowEdge)),
			},
			children:    noChildren,
			interactive: true,
		},
		"lanes": {
			required: []string{"actors", "moves"},
			props: map[string]propCheck{
				"actors":    maxLen(maxLaneActors, listOf(laneActor)),
				"moves":     maxLen(maxGraphMoves, listOf(laneMove)),
				"title":     isString,
				"collapsed": isBool,
				"count":     countNumber,
			},
			children:    childRule{min: 0, max: 3},
			interactive: true,
		},
		"runstrip": {
			required: []string{"runs"},
			props: map[string]propCheck{
				"runs":      maxLen(maxStripRuns, listOf(stripRun)),
				"now":       timeString,
				"next":      timeString,
				"paused":    maxLen(maxStripRuns, listOf(pausedSpan)),
				"selected":  isString,
				"title":     isString,
				"collapsed": isBool,
				"count":     countNumber,
			},
			children:    childRule{min: 0, max: 3},
			interactive: true,
		},
		"board": {
			props:       map[string]propCheck{"selected": isString, "focusColumn": isString, "action": actionCheck},
			children:    childRule{min: 0, max: maxBoardColumns, only: []string{"boardColumn"}},
			interactive: true,
		},
		"boardColumn": {
			required: []string{"title", "kind", "count"},
			props: map[string]propCheck{
				"title": isString, "kind": nonEmptyString, "count": countNumber, "rail": isBool, "more": countNumber,
				"groups": listOf(boardGroup), "cards": maxLen(maxBoardCards, listOf(boardCard)),
			},
			children: noChildren,
			check:    boardColumnCheck,
		},
		"composer": {
			props: map[string]propCheck{
				"placeholder": isString, "hint": isString, "agent": isString, "modes": listOf(optionCheck), "mode": isString, "pickers": listOf(pickerCheck), "chip": listOf(chipPartCheck),
				"commands": listOf(commandCheck), "attach": listOf(oneOf(attachSources)), "attachments": attachmentsCheck, "running": isBool, "steers": isBool, "docked": isBool, "disabled": isBool, "context": isString, "suggestion": isString, "continue": isString, "sendLabel": isString, "caption": isString,
				"lead":  objectCheck([]string{"text", "action"}, map[string]propCheck{"text": isString, "action": actionCheck, "help": isString}),
				"draft": objectCheck([]string{"text", "rev"}, map[string]propCheck{"text": isString, "rev": countNumber}),
			},
			children:    noChildren,
			interactive: true,
		},
	})
)

type validator struct {
	screen  bool
	nodes   int
	depth   int
	sparks  int
	ids     map[string]struct{}
	itemIDs map[string]struct{}
	columns []any
	path    []pathStep
}

func Validate(n sdui.Node) error {
	v := &validator{ids: map[string]struct{}{}}
	v.path = append(v.path, pathStep{index: -1, typ: n.Type})
	return v.node(n, 1)
}

func validateScreenTree(n sdui.Node) error {
	v := &validator{screen: true, ids: map[string]struct{}{}}
	v.path = append(v.path, pathStep{index: -1, typ: n.Type})
	return v.node(n, 1)
}

func hasV2Fields(n sdui.Node) bool {
	return n.When != nil || n.Fallback != nil || len(n.On) > 0 || len(n.Bind) > 0 || n.ShowIf != ""
}

func CheckShortcut(combo string) error {
	return shortcutCheck(nil, combo)
}

func (v *validator) countNode() error {
	v.nodes++
	if v.nodes > maxNodes {
		return fmt.Errorf("more than %d nodes", maxNodes)
	}
	return nil
}

func (v *validator) node(n sdui.Node, depth int) error {
	if depth > maxDepth {
		return v.invalid("depth exceeds %d", maxDepth)
	}
	if err := v.countNode(); err != nil {
		return v.invalid("%v", err)
	}
	v.depth = depth
	if !v.screen && hasV2Fields(n) {
		return v.invalid("v2 field in a slot tree")
	}
	sp, ok := catalog[n.Type]
	if !ok {
		return v.invalid("unknown type %q", n.Type)
	}
	if err := v.identity(n, sp); err != nil {
		return err
	}
	if err := v.checkProps(n, sp); err != nil {
		return err
	}
	if err := v.checkChildCount(n, sp); err != nil {
		return err
	}
	if sp.check != nil {
		if err := sp.check(v, n); err != nil {
			return v.invalid("%v", err)
		}
	}
	if raw, ok := n.Props[sdui.NewerProp]; ok {
		if err := v.newer(n, raw); err != nil {
			return err
		}
	}
	for i, c := range n.Children {
		v.path = append(v.path, pathStep{index: i, typ: c.Type})
		if err := v.node(c, depth+1); err != nil {
			return err
		}
		v.path = v.path[:len(v.path)-1]
	}
	if n.Fallback != nil {
		v.path = append(v.path, pathStep{index: fallbackStep, typ: n.Fallback.Type})
		if err := v.node(*n.Fallback, depth+1); err != nil {
			return err
		}
		v.path = v.path[:len(v.path)-1]
	}
	return nil
}

func (v *validator) newer(older sdui.Node, raw any) error {
	norm, err := normalize(map[string]any{sdui.NewerProp: raw})
	if err != nil {
		return v.invalid("props: %v", err)
	}
	fields, _ := norm[sdui.NewerProp].(map[string]any)
	typ, _ := fields["type"].(string)
	props, ok := fields["props"].(map[string]any)
	if !ok || len(fields) != 2 {
		return v.invalid("prop %s: must be {type, props}", sdui.NewerProp)
	}
	if !sdui.AfterStore(typ) {
		return v.invalid("prop %s: type %q has no older form", sdui.NewerProp, typ)
	}
	n := sdui.Node{Type: typ, ID: older.ID, Props: props, Fallback: &older}
	v.path = append(v.path, pathStep{index: newerStep, typ: typ})
	if err := v.countNode(); err != nil {
		return v.invalid("%v", err)
	}
	sp := catalog[typ]
	if sp.interactive && n.ID == "" {
		return v.invalid("missing id")
	}
	if err := v.checkProps(n, sp); err != nil {
		return err
	}
	if err := v.checkChildCount(n, sp); err != nil {
		return err
	}
	if sp.check != nil {
		if err := sp.check(v, n); err != nil {
			return v.invalid("%v", err)
		}
	}
	v.path = v.path[:len(v.path)-1]
	return nil
}

func (v *validator) identity(n sdui.Node, sp spec) error {
	if n.ID == "" {
		if sp.interactive {
			return v.invalid("missing id")
		}
		return nil
	}
	if v.screen && strings.Contains(n.ID, "#") {
		return v.invalid("id %q contains #", n.ID)
	}
	if _, dup := v.ids[n.ID]; dup {
		return v.invalid("duplicate id %q", n.ID)
	}
	v.ids[n.ID] = struct{}{}
	return nil
}

func (v *validator) checkProps(n sdui.Node, sp spec) error {
	props, err := normalize(n.Props)
	if err != nil {
		return v.invalid("props: %v", err)
	}
	if sp.prepare != nil {
		sp.prepare(v, props)
	}
	for _, name := range sp.required {
		if _, ok := props[name]; !ok {
			return v.invalid("missing prop %s", name)
		}
	}
	for name, value := range props {
		if name == sdui.NewerProp && !v.screen {
			continue
		}
		check, ok := sp.props[name]
		if !ok {
			return v.invalid("unknown prop %s", name)
		}
		v.itemIDs = nil
		if err := check(v, value); err != nil {
			return v.invalid("prop %s: %v", name, err)
		}
	}
	return nil
}

func (v *validator) checkChildCount(n sdui.Node, sp spec) error {
	count := len(n.Children)
	if count < sp.children.min || (sp.children.max >= 0 && count > sp.children.max) {
		return v.invalid("invalid child count %d", count)
	}
	var seen map[string]bool
	for _, c := range n.Children {
		if len(sp.children.only) > 0 && !slices.Contains(sp.children.only, c.Type) {
			return v.invalid("child %s not allowed; only %v", c.Type, sp.children.only)
		}
		if slices.Contains(sp.children.once, c.Type) {
			if seen[c.Type] {
				return v.invalid("more than one %s child", c.Type)
			}
			if seen == nil {
				seen = map[string]bool{}
			}
			seen[c.Type] = true
		}
	}
	return nil
}

func normalize(props map[string]any) (map[string]any, error) {
	if len(props) == 0 {
		return nil, nil
	}
	if jsonNative(props) {
		return props, nil
	}
	raw, err := json.Marshal(props)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func jsonNative(v any) bool {
	switch v := v.(type) {
	case nil, string, bool:
		return true
	case float64:
		return !math.IsNaN(v) && !math.IsInf(v, 0)
	case []any:
		for _, e := range v {
			if !jsonNative(e) {
				return false
			}
		}
		return true
	case map[string]any:
		for _, e := range v {
			if !jsonNative(e) {
				return false
			}
		}
		return true
	}
	return false
}

const (
	fallbackStep = -2
	newerStep    = -3
)

type pathStep struct {
	index int
	typ   string
}

func (v *validator) invalid(format string, args ...any) error {
	var b strings.Builder
	for _, st := range v.path {
		if st.index >= 0 {
			b.WriteString("[" + strconv.Itoa(st.index) + "].")
		}
		if st.index == fallbackStep {
			b.WriteString(".fallback.")
		}
		if st.index == newerStep {
			b.WriteString(".newer.")
		}
		b.WriteString(st.typ)
	}
	return fmt.Errorf("%w: %s: %s", ErrInvalidTree, b.String(), fmt.Sprintf(format, args...))
}

func isString(_ *validator, v any) error {
	if _, ok := v.(string); !ok {
		return errors.New("must be a string")
	}
	return nil
}

func stringMap(_ *validator, v any) error {
	obj, ok := v.(map[string]any)
	if !ok {
		return errors.New("must be an object")
	}
	for name, value := range obj {
		if _, ok := value.(string); !ok {
			return fmt.Errorf("%s: must be a string", name)
		}
	}
	return nil
}

func codeLinksCheck(c *validator, v any) error {
	obj, ok := v.(map[string]any)
	if !ok {
		return errors.New("must be an object")
	}
	link := objectCheck([]string{"path", "line"}, map[string]propCheck{"path": nonEmptyString, "line": lineNumber, "col": lineNumber})
	for name, value := range obj {
		if err := link(c, value); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func cardLinksCheck(c *validator, v any) error {
	obj, ok := v.(map[string]any)
	if !ok {
		return errors.New("must be an object")
	}
	link := objectCheck([]string{"id", "title"}, map[string]propCheck{"id": nonEmptyString, "title": isString})
	for name, value := range obj {
		if err := link(c, value); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func nonEmptyString(_ *validator, v any) error {
	if s, ok := v.(string); !ok || s == "" {
		return errors.New("must be a non-empty string")
	}
	return nil
}

func timeString(_ *validator, v any) error {
	s, ok := v.(string)
	if !ok {
		return errors.New("must be an RFC 3339 time")
	}
	if _, err := time.Parse(time.RFC3339, s); err != nil {
		return errors.New("must be an RFC 3339 time")
	}
	return nil
}

func isBool(_ *validator, v any) error {
	if _, ok := v.(bool); !ok {
		return errors.New("must be a boolean")
	}
	return nil
}

func sheetCheck(c *validator, n sdui.Node) error {
	if c.depth != 2 {
		return errors.New("a sheet must be a child of the slot's root node")
	}
	cancel, _ := n.Props["cancel"].(string)
	if !hasButton(n.Children, cancel) {
		return fmt.Errorf("cancel %q is not the action of a button in the sheet", cancel)
	}
	return nil
}

func boardColumnCheck(c *validator, n sdui.Node) error {
	if n.ID == "" {
		return errors.New("a boardColumn needs an id")
	}
	if len(c.path) < 2 || c.path[len(c.path)-2].typ != "board" {
		return errors.New("a boardColumn must be a child of a board")
	}
	return nil
}

func documentCheck(_ *validator, n sdui.Node) error {
	path, _ := n.Props["path"].(string)
	if n.Props["kind"] == sdui.DocumentArtifact && path != "" && !strings.HasPrefix(path, "/") {
		return fmt.Errorf("an artifact's path %q must be absolute", path)
	}
	ask, _ := n.Props["ask"].(string)
	action, _ := n.Props["action"].(string)
	switch {
	case n.Props["kind"] == sdui.DocumentAsk && (ask == "" || action == ""):
		return errors.New("an ask document needs its ask state and an action")
	case n.Props["kind"] != sdui.DocumentAsk && (ask != "" || action != ""):
		return errors.New("only an ask document takes ask and action")
	}
	return nil
}

func hasButton(nodes []sdui.Node, action string) bool {
	return slices.ContainsFunc(nodes, func(c sdui.Node) bool {
		return c.Type == "button" && c.Props["action"] == action || hasButton(c.Children, action)
	})
}

func actionCheck(_ *validator, v any) error {
	s, ok := v.(string)
	if !ok || len(s) == 0 || len(s) > maxActionLen || !actionPattern.MatchString(s) {
		return fmt.Errorf("must match %s and be 1-%d characters", actionPattern, maxActionLen)
	}
	return nil
}

func shortcutCheck(_ *validator, v any) error {
	s, ok := v.(string)
	if !ok || !shortcutPattern.MatchString(s) {
		return fmt.Errorf("must be a key combo like cmd+r, opt+1 or p")
	}
	bare := !strings.Contains(s, "cmd+") && !strings.Contains(s, "ctrl+") && !strings.Contains(s, "opt+")
	if key := s[strings.LastIndex(s, "+")+1:]; bare && slices.Contains(reservedKeys, key) {
		return fmt.Errorf("%s without cmd, ctrl or opt is reserved for the app", key)
	}
	return nil
}

func oneOf(allowed []string) propCheck {
	return func(_ *validator, v any) error {
		s, ok := v.(string)
		if !ok || !slices.Contains(allowed, s) {
			return fmt.Errorf("must be one of %v", allowed)
		}
		return nil
	}
}

func sessionIDCheck(_ *validator, v any) error {
	s, ok := v.(string)
	if !ok || !id.Valid("ses", s) {
		return errors.New("must be a valid session id")
	}
	return nil
}

func loopbackURL(_ *validator, v any) error {
	s, ok := v.(string)
	if !ok {
		return errors.New("must be a string")
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" {
		return errors.New("must be an http://127.0.0.1:<port> URL")
	}
	return nil
}

func number(valid func(float64) bool, rule string) propCheck {
	return func(_ *validator, v any) error {
		n, ok := v.(float64)
		if !ok || !valid(n) {
			return fmt.Errorf("must be %s", rule)
		}
		return nil
	}
}

func listOf(item propCheck) propCheck {
	return arrayOf(func(c *validator, v any) error {
		if err := c.countNode(); err != nil {
			return err
		}
		return item(c, v)
	})
}

func arrayOf(item propCheck) propCheck {
	return func(c *validator, v any) error {
		if v == nil {
			return nil
		}
		list, ok := v.([]any)
		if !ok {
			return errors.New("must be an array")
		}
		for i, e := range list {
			if err := item(c, e); err != nil {
				return fmt.Errorf("[%d]: %w", i, err)
			}
		}
		return nil
	}
}

func maxLen(limit int, check propCheck) propCheck {
	return func(c *validator, v any) error {
		if list, ok := v.([]any); ok && len(list) > limit {
			return fmt.Errorf("more than %d entries", limit)
		}
		return check(c, v)
	}
}

func objectCheck(required []string, fields map[string]propCheck) propCheck {
	return func(c *validator, v any) error {
		obj, ok := v.(map[string]any)
		if !ok {
			return errors.New("must be an object")
		}
		for _, name := range required {
			if _, ok := obj[name]; !ok {
				return fmt.Errorf("missing field %s", name)
			}
		}
		for name, value := range obj {
			check, ok := fields[name]
			if !ok {
				return fmt.Errorf("unknown field %s", name)
			}
			if err := check(c, value); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		return nil
	}
}

func uniqueItemID(c *validator, v any) error {
	s, ok := v.(string)
	if !ok {
		return errors.New("must be a string")
	}
	if s == "" {
		return errors.New("must not be empty")
	}
	if _, dup := c.itemIDs[s]; dup {
		return fmt.Errorf("duplicate item id %q", s)
	}
	if c.itemIDs == nil {
		c.itemIDs = map[string]struct{}{}
	}
	c.itemIDs[s] = struct{}{}
	return nil
}

func itemCheck(c *validator, v any) error {
	if err := objectCheck(itemRequired, itemFields)(c, v); err != nil {
		return err
	}
	obj, _ := v.(map[string]any)
	if section, _ := obj["section"].(bool); section {
		for _, name := range []string{"menu", "shortcut"} {
			if _, ok := obj[name]; ok {
				return fmt.Errorf("section item takes no %s", name)
			}
		}
	}
	lead, _ := obj["lead"].(string)
	excerpt, _ := obj["excerpt"].(string)
	detail, _ := obj["detail"].(string)
	caption, _ := obj["caption"].(string)
	if lead != "" && detail != lead && !strings.HasPrefix(detail, lead+sdui.RowSeparator) {
		return errors.New("lead is not in detail, which a store phone reads; make the rows with sdui.List")
	}
	if excerpt != "" && caption == "" {
		return errors.New("excerpt without caption, which a store phone reads; make the rows with sdui.List")
	}
	if cells, _ := obj["cells"].([]any); len(cells) > 0 && detail == "" && obj["section"] != true {
		return errors.New("cells without detail, which a store phone reads; make the rows with sdui.List")
	}
	grid, _ := obj["grid"].(map[string]any)
	if now, _ := grid["now"].([]any); len(now) > 0 && caption == "" {
		return errors.New("grid now without caption, which a client that does not know grid reads")
	}
	return nil
}

func gridCheck(c *validator, v any) error {
	if err := objectCheck([]string{"column"}, gridFields)(c, v); err != nil {
		return err
	}
	grid, _ := v.(map[string]any)
	if change, _ := grid["change"].(string); change != "" && grid["still"] == true {
		return errors.New("a still grid item takes no change: it has no action")
	}
	return nil
}

func swappedCheck(_ *validator, n sdui.Node) error {
	if n.Fallback == nil {
		return errors.New("needs a fallback for a client that does not know it; make it with its constructor in pkg/sdui")
	}
	if len(n.On) > 0 || len(n.Bind) > 0 || n.When != nil || n.ShowIf != "" {
		return errors.New("carries only props, so that a slot tree can swap it for its fallback")
	}
	return nil
}

func headerBadgeCheck(c *validator, v any) error {
	return objectCheck([]string{"text"}, map[string]propCheck{"text": isString, "tone": oneOf(badgeTones), "outline": isBool, "id": isString, "action": isString, "icon": isString, "help": isString, "waits": isBool})(c, v)
}

func reposSegmentCheck(c *validator, v any) error {
	return objectCheck([]string{"text"}, map[string]propCheck{"text": isString, "tone": oneOf(badgeTones)})(c, v)
}

func reposRowCheck(c *validator, v any) error {
	return objectCheck([]string{"id", "order", "name", "landsBy", "state"}, map[string]propCheck{
		"id": isString, "order": countNumber, "name": isString, "path": isString, "session": isString, "landsBy": isString, "landsIcon": isString, "source": isString,
		"state": isString, "tone": oneOf(badgeTones), "icon": isString, "opens": isBool, "open": isBool, "cursor": isBool,
		"tail": isString, "note": isString, "actions": isString, "foldKey": isString,
	})(c, v)
}

func impactRowCheck(c *validator, v any) error {
	return objectCheck([]string{"id", "icon", "title"}, map[string]propCheck{
		"id": isString, "icon": isString, "tone": oneOf(badgeTones), "title": isString, "count": isString,
	})(c, v)
}

func optionCheck(c *validator, v any) error {
	return objectCheck([]string{"value", "label"}, map[string]propCheck{"value": isString, "label": isString})(c, v)
}

func choiceOptionCheck(c *validator, v any) error {
	return objectCheck([]string{"value", "label"}, map[string]propCheck{"value": isString, "label": isString, "description": isString, "shortcut": shortcutCheck, "hint": isString, "on": isBool, "aside": choiceAsideCheck})(c, v)
}

func choiceAsideCheck(c *validator, v any) error {
	return objectCheck([]string{"id", "state"}, map[string]propCheck{"id": nonEmptyString, "state": oneOf(asideStates)})(c, v)
}

func choiceOtherCheck(c *validator, v any) error {
	return objectCheck([]string{"id", "label"}, map[string]propCheck{"id": isString, "label": isString, "placeholder": isString, "shortcut": shortcutCheck, "hint": isString, "on": isBool, "value": isString, "focus": countNumber, "aside": choiceAsideCheck})(c, v)
}

func headerActionCheck(c *validator, v any) error {
	return objectCheck([]string{"id", "label", "action"}, map[string]propCheck{"id": nonEmptyString, "label": isString, "glyph": isString, "key": shortcutCheck, "help": isString, "helpAnswered": isString, "helpAnsweredMany": isString, "action": actionCheck})(c, v)
}

func timerCheck(c *validator, v any) error {
	return objectCheck([]string{"since"}, map[string]propCheck{"tone": oneOf(badgeTones), "since": countNumber})(c, v)
}

func menuEntryCheck(c *validator, v any) error {
	return objectCheck([]string{"action", "label"}, map[string]propCheck{"action": actionCheck, "label": isString, "confirm": isString, "key": menuKeyCheck, "disabled": isBool, "divider": isBool, "destructive": isBool, "clientAction": oneOf(menuClientActions)})(c, v)
}

func menuKeyCheck(_ *validator, v any) error {
	s, ok := v.(string)
	if !ok || !menuKeyPattern.MatchString(s) {
		return fmt.Errorf("must be one lowercase letter or digit, or cmd+delete")
	}
	return nil
}

func changesCheck(c *validator, v any) error {
	return objectCheck([]string{"added", "removed"}, map[string]propCheck{"added": countNumber, "removed": countNumber})(c, v)
}

func planEntryCheck(c *validator, v any) error {
	return objectCheck([]string{"content", "status"}, map[string]propCheck{"content": isString, "status": oneOf(planStatuses)})(c, v)
}

func toolBodyCheck(c *validator, v any) error {
	return objectCheck([]string{"format", "text"}, map[string]propCheck{"format": oneOf(toolFormats), "text": isString})(c, v)
}

func cardActionCheck(c *validator, v any) error {
	return objectCheck([]string{"action", "label"}, map[string]propCheck{"action": actionCheck, "label": isString, "icon": isString, "value": payloadCheck})(c, v)
}

func permissionOptionCheck(c *validator, v any) error {
	return objectCheck([]string{"id", "label"}, map[string]propCheck{
		"id": uniqueItemID, "label": isString, "kind": oneOf(permissionKinds), "shortcut": shortcutCheck, "short": isString, "tone": oneOf(badgeTones), "menu": isBool, "rule": isString, "scope": isString, "workspace": isString, "confirmTitle": isString, "confirmText": isString,
	})(c, v)
}

func connectRepoCheck(c *validator, v any) error {
	return objectCheck([]string{"key", "name"}, map[string]propCheck{
		"key": isString, "name": isString, "path": isString, "remote": isString, "state": isString, "warn": isBool, "clone": isBool,
		"reason": isString, "landsBy": isString, "source": isString, "brings": isString, "trust": isString, "folded": isBool,
	})(c, v)
}

var (
	quizTypes    = []string{"line", "range", "value", "text", "choice"}
	quizStates   = []string{"asking", "sending", "checking", "answered", "skipped", "cancelled"}
	quizPicks    = []string{"line", "range", "none"}
	quizVerdicts = []string{"correct", "close", "wrong", "pending"}
	lineNumber   = number(func(n float64) bool { return n >= 1 && n == math.Trunc(n) }, "a line number")
)

func quizExcerptCheck(c *validator, v any) error {
	return objectCheck([]string{"file", "commit", "rows", "pick", "span"}, map[string]propCheck{
		"file": isString, "span": isString, "commit": isString, "rows": arrayOf(quizRowCheck), "pick": oneOf(quizPicks), "picked": arrayOf(lineNumber), "cursor": lineNumber,
		"open": objectCheck([]string{"label"}, map[string]propCheck{"label": isString, "shortcut": shortcutCheck}),
	})(c, v)
}

func quizRowCheck(c *validator, v any) error {
	if obj, ok := v.(map[string]any); ok && obj["fold"] != nil {
		return objectCheck([]string{"fold"}, map[string]propCheck{"fold": isString})(c, v)
	}
	return objectCheck([]string{"n", "text"}, map[string]propCheck{"n": lineNumber, "text": isString, "tone": oneOf(badgeTones), "label": isString})(c, v)
}

func quizOptionCheck(c *validator, v any) error {
	return objectCheck([]string{"value", "label", "key"}, map[string]propCheck{"value": isString, "label": isString, "key": isString, "on": isBool})(c, v)
}

func quizConfidenceCheck(c *validator, v any) error {
	level := objectCheck([]string{"value", "label", "key"}, map[string]propCheck{"value": isString, "label": isString, "key": isString})
	return objectCheck([]string{"label", "levels", "enabled", "sends", "holdMs"}, map[string]propCheck{
		"label": isString, "levels": arrayOf(level), "value": isString, "enabled": isBool, "needsRating": isBool, "sends": isBool, "holdMs": nonNegative, "hint": isString,
	})(c, v)
}

func quizRevealCheck(c *validator, v any) error {
	return objectCheck([]string{"verdict", "label", "yours"}, map[string]propCheck{
		"verdict": oneOf(quizVerdicts), "label": isString, "yours": isString, "confidence": isString, "answer": isString, "why": isString, "ref": isString, "flag": oneOf([]string{"sure_wrong"}), "note": isString,
	})(c, v)
}

func quizLabelsCheck(c *validator, v any) error {
	return objectCheck([]string{"skip", "undo", "sending", "fold", "answerHint", "you", "answer", "allLines", "secondsLeft", "sayIt", "openOnMac", "line", "range"}, map[string]propCheck{
		"skip": isString, "undo": isString, "sending": isString, "fold": isString, "answerHint": isString, "you": isString, "answer": isString, "allLines": isString, "secondsLeft": isString, "sayIt": isString, "openOnMac": isString, "line": isString, "range": isString,
	})(c, v)
}

var (
	stepActions = []string{"continue", "test_me", "show_me", "go_deeper", "smaller_steps", "end"}
	tourStates  = []string{"known", "shaky", "missed", "current", "not_yet"}
	tourOffers  = []string{"ask_again", "go_back"}
	tourSpec    = spec{
		required: []string{"session", "title", "step", "of", "stepLabel", "summary", "counts", "concepts", "legend", "shown"},
		props: map[string]propCheck{
			"session": isString, "title": isString, "step": nonNegative, "of": nonNegative, "stepLabel": isString, "summary": isString, "current": isString,
			"counts":   objectCheck([]string{"known", "shaky", "missed", "notYet"}, map[string]propCheck{"known": nonNegative, "shaky": nonNegative, "missed": nonNegative, "notYet": nonNegative}),
			"concepts": arrayOf(tourConceptCheck), "edges": arrayOf(objectCheck([]string{"from", "to"}, map[string]propCheck{"from": isString, "to": isString, "branch": isBool})),
			"legend": arrayOf(objectCheck([]string{"state", "label"}, map[string]propCheck{"state": oneOf(tourStates), "label": isString})),
			"shown":  isBool, "shortcut": shortcutCheck, "action": actionCheck, "end": stepActionCheck,
		},
		children:    noChildren,
		interactive: true,
	}
)

func stepActionCheck(c *validator, v any) error {
	return objectCheck([]string{"id", "label", "enabled"}, map[string]propCheck{"id": oneOf(stepActions), "label": isString, "enabled": isBool, "primary": isBool, "shortcut": shortcutCheck})(c, v)
}

func stepAsideCheck(c *validator, v any) error {
	return objectCheck([]string{"step", "title", "open"}, map[string]propCheck{"step": isString, "title": isString, "open": isBool, "session": isString})(c, v)
}

func tourConceptCheck(c *validator, v any) error {
	ref := objectCheck([]string{"id", "label"}, map[string]propCheck{"id": isString, "label": isString})
	offer := objectCheck([]string{"id", "label"}, map[string]propCheck{"id": oneOf(tourOffers), "label": isString})
	return objectCheck([]string{"id", "label", "state", "stateLabel", "step", "stepLabel", "depth"}, map[string]propCheck{
		"id": isString, "label": isString, "state": oneOf(tourStates), "stateLabel": isString, "step": nonNegative, "stepLabel": isString, "depth": nonNegative,
		"note": isString, "links": arrayOf(ref), "offers": arrayOf(offer),
	})(c, v)
}

func connectEffectCheck(c *validator, v any) error {
	return objectCheck([]string{"text"}, map[string]propCheck{"text": isString, "note": isString})(c, v)
}

func pickerCheck(c *validator, v any) error {
	return objectCheck([]string{"id", "value", "options"}, map[string]propCheck{
		"id": isString, "title": isString, "help": isString, "value": isString, "options": listOf(optionCheck), "toggle": isBool, "section": oneOf(sdui.ChipMenus),
	})(c, v)
}

func chipPartCheck(c *validator, v any) error {
	return objectCheck([]string{"text"}, map[string]propCheck{"text": isString, "title": isString, "menu": oneOf(sdui.ChipMenus), "help": isString, "nonDefault": isBool})(c, v)
}

func commandCheck(c *validator, v any) error {
	return objectCheck([]string{"name"}, map[string]propCheck{"name": isString, "description": isString, "hint": isString})(c, v)
}

func payloadCheck(_ *validator, v any) error {
	if obj, ok := v.(map[string]any); ok {
		for name, field := range obj {
			if !isScalar(field) {
				return fmt.Errorf("field %s must be a string, number or boolean", name)
			}
		}
		return nil
	}
	if !isScalar(v) {
		return errors.New("must be a string, number, boolean or an object of those")
	}
	return nil
}

func isScalar(v any) bool {
	switch v.(type) {
	case string, float64, bool:
		return true
	}
	return false
}

var (
	treeOpens      = []string{"session", "run", "graph", "gate"}
	rowMarkStates  = []string{sdui.MarkQuiet, sdui.MarkFull, sdui.MarkFront, sdui.MarkKeys, sdui.MarkStart}
	treeBlockCheck = objectCheck([]string{"tone"}, map[string]propCheck{"tone": oneOf(badgeTones), "fill": isBool})
	rowMarkCheck   = objectCheck([]string{"id", "icon", "action", "label"}, map[string]propCheck{"id": isString, "icon": isString, "text": isString, "state": oneOf(rowMarkStates), "action": isString, "label": isString})
	treeAddCheck   = objectCheck([]string{"action", "label"}, map[string]propCheck{"action": isString, "label": isString, "help": isString})
	treeDockRows   = objectCheck([]string{"id", "label"}, map[string]propCheck{
		"id": isString, "label": isString, "icon": isString, "detail": isString, "state": isString, "attention": isBool, "expanded": isBool,
		"rows": listOf(treeItemCheck), "add": treeAddCheck, "cap": countNumber,
	})
)

func treeDockCheck(c *validator, v any) error {
	if err := treeDockRows(c, v); err != nil {
		return err
	}
	m, _ := v.(map[string]any)
	if rows, _ := m["rows"].([]any); len(rows) > 0 {
		if n, _ := m["cap"].(float64); n < 1 {
			return errors.New("cap must be at least 1 when the dock row has rows")
		}
	}
	return nil
}

func treeItemCheck(c *validator, v any) error {
	c.depth++
	defer func() { c.depth-- }()
	if c.depth > maxDepth {
		return fmt.Errorf("depth exceeds %d", maxDepth)
	}
	fields := map[string]propCheck{
		"muted": isBool, "faint": isBool, "action": isBool, "hasChildren": isBool, "expanded": isBool, "children": listOf(treeItemCheck),
		"badges": listOf(headerBadgeCheck), "changes": changesCheck, "detailTone": oneOf(detailTones), "detailFaint": isBool,
		"labelIcon": isString, "pinned": isBool, "open": oneOf(treeOpens), "mirrorOf": isString, "keepFolded": isBool, "fixed": isBool, "help": isString,
		"number": rowNumber, "place": isString, "trail": isString, "add": treeAddCheck, "caption": isString, "block": treeBlockCheck, "marks": listOf(rowMarkCheck), "offer": isString, "thin": isBool,
		"mark": objectCheck([]string{"monogram", "label"}, map[string]propCheck{"monogram": isString, "label": isString}),
	}
	for k, f := range itemFields {
		if k == "section" || k == "disabled" || k == "footer" {
			continue
		}
		if _, ok := fields[k]; !ok {
			fields[k] = f
		}
	}
	return objectCheck(itemRequired, fields)(c, v)
}

var (
	columnCheck = objectCheck([]string{"id", "title"}, map[string]propCheck{
		"id": uniqueItemID, "title": isString, "align": oneOf(columnAligns), "width": nonNegative,
		"truncate": oneOf(truncates), "priority": priorityNumber,
	})
	tableRowCheck = objectCheck([]string{"id", "cells"}, map[string]propCheck{
		"id": uniqueItemID, "depth": depthNumber, "hasChildren": isBool, "expanded": isBool, "muted": isBool, "group": isBool, "cells": cellsCheck,
	})
	cellCheck = objectCheck(nil, map[string]propCheck{
		"text": isString, "bar": unitNumber, "tone": oneOf(cellTones), "spark": objectCheck([]string{"values", "max"}, sparkFields), "since": nonNegative,
		"action": actionCheck, "label": isString,
	})
	sortCheck  = objectCheck([]string{"column"}, map[string]propCheck{"column": columnID, "desc": isBool})
	cellsArray = arrayOf(cellCheck)
)

func cellsCheck(c *validator, v any) error {
	cells, _ := v.([]any)
	if len(cells) != len(c.columns) {
		return fmt.Errorf("%d cells for %d columns", len(cells), len(c.columns))
	}
	return cellsArray(c, v)
}

func columnID(c *validator, v any) error {
	s, ok := v.(string)
	if !ok {
		return errors.New("must be a string")
	}
	for _, col := range c.columns {
		if fields, _ := col.(map[string]any); fields["id"] == s {
			return nil
		}
	}
	return fmt.Errorf("unknown column %q", s)
}

func sparkBudget(check propCheck) propCheck {
	return func(c *validator, v any) error {
		list, _ := v.([]any)
		c.sparks += len(list)
		if c.sparks > maxTreeSparkTotal {
			return fmt.Errorf("more than %d spark values in the tree", maxTreeSparkTotal)
		}
		return check(c, v)
	}
}
