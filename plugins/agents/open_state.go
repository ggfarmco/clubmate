package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	kindOpenItems   = "open-items"
	kindOpenChanged = "open-items/changed"

	itemIDPrefix  = "oi-"
	openEntryID   = "open-"
	answerArrow   = " → "
	nonePrefix    = "None of these: "
	answersPrefix = "Answers: "
	doPrefix      = "do: "

	openNoteRunes = 80
)

type openState struct {
	opens    []*entry
	nextItem int
}

type openItemsPayload struct {
	Items    []openItem `json:"items,omitempty"`
	Overflow []int      `json:"overflow,omitempty"`
}

type openChange struct {
	Resolved  []openResolution `json:"resolved,omitempty"`
	Withdrawn []string         `json:"withdrawn,omitempty"`
	Told      []string         `json:"told,omitempty"`
	Later     bool             `json:"later,omitempty"`
}

type openResolution struct {
	Item        string `json:"item"`
	State       string `json:"state"`
	Answer      string `json:"answer,omitempty"`
	FromMessage bool   `json:"fromMessage,omitempty"`
	Task        int    `json:"task,omitempty"`
}

type openPick struct {
	item   openItem
	answer string
}

type openPicks struct {
	decisions []openPick
	offers    []openPick
}

func (s *session) postOpen(items []openItem, state string) []string {
	s.mu.Lock()
	s.loadLocked()
	ids := make([]string, 0, len(items))
	posted := slices.Clone(items)
	for i := range posted {
		posted[i].ID, posted[i].State = itemIDPrefix+strconv.Itoa(s.nextItem+i+1), state
		ids = append(ids, posted[i].ID)
	}
	s.recordLocked(s.actor(), kindOpenItems, openItemsPayload{Items: posted})
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return ids
}

func (s *session) closeOpen(answered []answeredItem, withdrawn []string) error {
	if len(answered) == 0 && len(withdrawn) == 0 {
		return nil
	}
	s.mu.Lock()
	s.loadLocked()
	change, err := s.closingLocked(answered, withdrawn)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	s.recordLocked(s.actor(), kindOpenChanged, change)
	s.mu.Unlock()
	s.changed(changeStatus, true)
	return nil
}

func (s *session) closingLocked(answered []answeredItem, withdrawn []string) (openChange, error) {
	change := openChange{Withdrawn: slices.Clone(withdrawn)}
	named := map[string]bool{}
	for _, id := range withdrawn {
		if it, ok := s.itemLocked(id); !ok || it.State != itemOpen {
			return openChange{}, fmt.Errorf("%w: %s", errNotOpen, id)
		}
		named[id] = true
	}
	for _, ans := range answered {
		it, ok := s.itemLocked(ans.ID)
		text := strings.TrimSpace(ans.Answer)
		switch {
		case !ok || it.State != itemOpen:
			return openChange{}, fmt.Errorf("%w: %s", errNotOpen, ans.ID)
		case named[ans.ID]:
			return openChange{}, fmt.Errorf("%s: %w", ans.ID, errClosedTwice)
		case text == "":
			return openChange{}, fmt.Errorf("%s: %w", ans.ID, errNoAnswerText)
		case !it.heard:
			return openChange{}, fmt.Errorf("%s: %w", ans.ID, errNoMessage)
		}
		named[ans.ID] = true
		change.Resolved = append(change.Resolved, openResolution{Item: ans.ID, State: itemAnswered, Answer: text, FromMessage: true})
	}
	return change, nil
}

func (s *session) openNote(args promptArgs) string {
	if !args.User || !userWrote(args.From, args.Text) {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openNoteLocked(args.Answered)
}

func (s *session) openNoteLocked(answered []string) string {
	s.loadLocked()
	var lines []string
	for _, it := range s.openItemsLocked() {
		if !slices.Contains(answered, it.ID) {
			lines = append(lines, it.ID+" "+strconv.Quote(clipRunes(oneLine(it.ref().Text), openNoteRunes)))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return fmt.Sprintf(openNoteFormat, strings.Join(lines, "; "))
}

func userWrote(from, text string) bool {
	return from == "" && text != convertText && !strings.HasPrefix(text, askDocSteerText)
}

func (s *session) hearOpen() {
	for _, en := range s.opens {
		en.Items = slices.Clone(en.Items)
		for i := range en.Items {
			en.Items[i].heard = true
		}
	}
}

func (s *session) openRefs() []openRef {
	items := s.openList()
	out := make([]openRef, 0, len(items))
	for _, it := range items {
		out = append(out, it.ref())
	}
	return out
}

func (s *session) dropUnheard(items []openItem) ([]openItem, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	var fresh []openItem
	var unheard []string
	for _, it := range items {
		if id := s.unheardLocked(it); id != "" {
			unheard = append(unheard, id)
			continue
		}
		fresh = append(fresh, it)
	}
	return fresh, unheard
}

func (s *session) unheardLocked(item openItem) string {
	for _, en := range s.opens {
		for _, it := range en.Items {
			if !it.sameAs(item) {
				continue
			}
			if it.State == itemNo && !it.told || it.State == itemAnswered && s.answerQueuedLocked(it.ID) {
				return it.ID
			}
		}
	}
	return ""
}

func (s *session) answerQueuedLocked(id string) bool {
	return slices.ContainsFunc(s.queue, func(q queuedPrompt) bool { return slices.Contains(q.Answered, id) })
}

func (s *session) resolveOpen(change openChange) {
	s.mu.Lock()
	s.loadLocked()
	s.recordLocked(actorUser, kindOpenChanged, change)
	s.mu.Unlock()
	s.changed(changeStatus, true)
}

func (s *session) openList() []openItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.openItemsLocked()
}

func (s *session) numberedOpen() []openItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	numbers := openNumbers(s.opens)
	var out []openItem
	for _, en := range s.opens {
		for _, it := range withNumbers(en.Items, numbers[en]) {
			if it.State == itemOpen {
				out = append(out, it)
			}
		}
	}
	return out
}

func (s *session) openItemsLocked() []openItem {
	var out []openItem
	for _, en := range s.opens {
		for _, it := range en.Items {
			if it.State == itemOpen {
				out = append(out, it)
			}
		}
	}
	return out
}

func (s *session) itemLocked(id string) (openItem, bool) {
	for _, en := range s.opens {
		if i := slices.IndexFunc(en.Items, func(it openItem) bool { return it.ID == id }); i >= 0 {
			return en.Items[i], true
		}
	}
	return openItem{}, false
}

func (s *session) openPicked(ids []string) ([]openItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if len(ids) == 0 {
		return s.openItemsLocked(), nil
	}
	out := make([]openItem, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return nil, errClosedTwice
		}
		seen[id] = true
		it, ok := s.itemLocked(id)
		if !ok || it.State != itemOpen {
			return nil, fmt.Errorf("%w: %s", errNotOpen, id)
		}
		out = append(out, it)
	}
	return out, nil
}

func (s *session) answerPicks(args openAnswerArgs) (openPicks, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	var picks openPicks
	named := map[string]bool{}
	for _, ans := range args.Answers {
		if named[ans.Item] {
			return openPicks{}, errClosedTwice
		}
		named[ans.Item] = true
		it, ok := s.itemLocked(ans.Item)
		switch {
		case !ok || it.State != itemOpen:
			return openPicks{}, fmt.Errorf("%w: %s", errNotOpen, ans.Item)
		case it.Kind != itemDecision:
			return openPicks{}, fmt.Errorf("%w: %s", errNotDecision, ans.Item)
		}
		text, err := ans.text(it)
		if err != nil {
			return openPicks{}, fmt.Errorf("%s: %w", it.Header, err)
		}
		picks.decisions = append(picks.decisions, openPick{item: it, answer: text})
	}
	for _, id := range args.Offers {
		if named[id] {
			return openPicks{}, errClosedTwice
		}
		named[id] = true
		it, ok := s.itemLocked(id)
		switch {
		case !ok || it.State != itemOpen:
			return openPicks{}, fmt.Errorf("%w: %s", errNotOpen, id)
		case it.Kind != itemOffer:
			return openPicks{}, fmt.Errorf("%w: %s", errNotOffer, id)
		}
		picks.offers = append(picks.offers, openPick{item: it})
	}
	return picks, nil
}

func (s *session) takeNoneLocked() string {
	var told, titles []string
	for _, en := range s.opens {
		for _, it := range en.Items {
			if it.State == itemNo && !it.told {
				told, titles = append(told, it.ID), append(titles, it.title())
			}
		}
	}
	if len(told) == 0 {
		return ""
	}
	s.recordLocked(actorClubmate, kindOpenChanged, openChange{Told: told})
	return nonePrefix + strings.Join(titles, "; ")
}

func (s *session) applyOpenItems(e envelope) {
	var p openItemsPayload
	if json.Unmarshal(e.Payload, &p) != nil {
		return
	}
	id := openEntryID + strconv.Itoa(e.Turn)
	_, seen := s.index[key(entryOpenItems, id)]
	en := s.upsert(entryOpenItems, id, e.Turn)
	if !seen {
		s.opens = append(s.opens, en)
	}
	items := slices.Clone(en.Items)
	for _, it := range p.Items {
		it.At = e.TS
		items = append(items, it)
	}
	en.Items, en.Overflow, en.Later = items, append(slices.Clone(en.Overflow), p.Overflow...), false
	s.lineOpen(en)
	s.nextItem += len(p.Items)
	s.countOpen()
}

func (s *session) applyOpenChanged(e envelope) {
	var p openChange
	if json.Unmarshal(e.Payload, &p) != nil {
		return
	}
	for _, r := range p.Resolved {
		s.editItem(r.Item, func(it *openItem) {
			it.State, it.Answer, it.FromMessage, it.Task, it.answered = r.State, r.Answer, r.FromMessage, r.Task, e.TS
		})
	}
	for _, id := range p.Told {
		s.editItem(id, func(it *openItem) { it.told = true })
	}
	for _, id := range p.Withdrawn {
		s.dropItem(id)
	}
	if p.Later {
		for _, en := range s.opens {
			if slices.ContainsFunc(en.Items, func(it openItem) bool { return it.State == itemOpen }) {
				en.Later = true
				s.touch(en)
			}
		}
	}
	s.countOpen()
}

func (s *session) editItem(id string, edit func(*openItem)) {
	for _, en := range s.opens {
		i := slices.IndexFunc(en.Items, func(it openItem) bool { return it.ID == id })
		if i < 0 {
			continue
		}
		en.Items = slices.Clone(en.Items)
		edit(&en.Items[i])
		s.lineOpen(en)
		s.touch(en)
		return
	}
}

func (s *session) lineOpen(en *entry) {
	en.Line = ""
	if !hasOpen(en) {
		en.Line = resolvedLine(en.Items, agentLabel(s.rec.Agent))
	}
}

func (s *session) dropItem(id string) {
	for _, en := range s.opens {
		if i := slices.IndexFunc(en.Items, func(it openItem) bool { return it.ID == id }); i >= 0 {
			en.Items = slices.Delete(slices.Clone(en.Items), i, i+1)
			s.lineOpen(en)
			s.touch(en)
			return
		}
	}
}

func (s *session) countOpen() {
	var since time.Time
	offers := 0
	items := s.openItemsLocked()
	for _, it := range items {
		if since.IsZero() || it.At.Before(since) {
			since = it.At
		}
		if it.Kind == itemOffer {
			offers++
		}
	}
	s.rec.OpenCount, s.rec.OpenDecisions, s.rec.OpenOffers, s.rec.OpenSince = len(items), len(items)-offers, offers, since
}

func (ans openAnswer) text(it openItem) (string, error) {
	picks := slices.DeleteFunc(append(slices.Clone(ans.Options), ans.Option), func(p string) bool { return p == "" })
	if len(picks) > 1 && !it.MultiSelect {
		return "", errOneOption
	}
	for _, p := range picks {
		if !slices.ContainsFunc(it.Options, func(o openOption) bool { return o.Label == p }) {
			return "", fmt.Errorf("%w: %q", errUnknownOption, p)
		}
	}
	if other := strings.TrimSpace(ans.Other); other != "" {
		picks = append(picks, other)
	}
	if len(picks) == 0 {
		return "", errNoAnswer
	}
	return strings.Join(picks, ", "), nil
}

func (p openPicks) prompt(note string) string {
	parts := make([]string, 0, len(p.decisions)+1)
	for _, d := range p.decisions {
		parts = append(parts, d.item.Header+answerArrow+d.answer)
	}
	if len(p.offers) > 0 {
		parts = append(parts, doPrefix+strings.Join(p.offerLabels(), ", "))
	}
	text := ""
	if len(parts) > 0 {
		text = answersPrefix + strings.Join(parts, "; ")
	}
	return strings.Join(nonEmpty(text, strings.TrimSpace(note)), "\n\n")
}

func (p openPicks) doText(note string) string {
	return strings.Join(nonEmpty(doPrefix+strings.Join(p.offerLabels(), ", "), strings.TrimSpace(note)), "\n\n")
}

func (p openPicks) offerLabels() []string {
	labels := make([]string, 0, len(p.offers))
	for _, o := range p.offers {
		labels = append(labels, o.item.Label)
	}
	return labels
}

func (p openPicks) resolved() []openResolution {
	out := p.offerResolved()
	for _, d := range p.decisions {
		out = append(out, openResolution{Item: d.item.ID, State: itemAnswered, Answer: d.answer})
	}
	return out
}

func (p openPicks) ids() []string {
	out := make([]string, 0, len(p.decisions)+len(p.offers))
	for _, r := range p.resolved() {
		out = append(out, r.Item)
	}
	return out
}

func (p openPicks) decisionItems() []openItem {
	out := make([]openItem, 0, len(p.decisions))
	for _, d := range p.decisions {
		d.item.Answer = d.answer
		out = append(out, d.item)
	}
	return out
}

func (p openPicks) offerItems() []openItem {
	out := make([]openItem, 0, len(p.offers))
	for _, o := range p.offers {
		out = append(out, o.item)
	}
	return out
}

func (p openPicks) offerResolved() []openResolution {
	out := make([]openResolution, 0, len(p.offers)+len(p.decisions))
	for _, o := range p.offers {
		out = append(out, openResolution{Item: o.item.ID, State: itemAnswered})
	}
	return out
}
