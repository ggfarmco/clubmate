package main

import "cmp"

func worksOnCard(recs []*record, card, named string) bool {
	byID := recordsByID(recs)
	rec, ok := byID[named]
	if !ok {
		return false
	}
	kind, mark := closedGroupOf(rec, byID)
	return kind == closedBoard && mark.aboutCard().WorksOn(card)
}

func shownCardSession(infos []sessionInfo, card string) (sessionInfo, bool) {
	var shown *sessionInfo
	for i := range infos {
		info := &infos[i]
		if ofCard(info, card) && (shown == nil || cardBefore(info, shown)) {
			shown = info
		}
	}
	if shown == nil {
		return sessionInfo{}, false
	}
	return *shown, true
}

func (rec *record) onCard(card string) bool {
	return rec.Card != nil && rec.Card.ID == card
}

func ofCard(info *sessionInfo, card string) bool {
	return info.Kind == "" && !info.closed() && !info.isAside() && info.onCard(card) && (!info.Card.Expert || info.NeedsYou)
}

func cardBefore(x, y *sessionInfo) bool {
	return cmp.Or(
		cmp.Compare(cardRank(x), cardRank(y)),
		waitOrder(x, y),
		y.CreatedAt.Compare(x.CreatedAt),
		cmp.Compare(x.ID, y.ID),
	) < 0
}

func waitOrder(x, y *sessionInfo) int {
	if x.Card.Expert && y.Card.Expert {
		return needSince(*x).Compare(needSince(*y))
	}
	return needSince(*y).Compare(needSince(*x))
}

func cardRank(info *sessionInfo) int {
	switch {
	case info.NeedsYou && !asksOnCard(info):
		return 0
	case info.NeedsYou:
		return 1
	case turnActive(*info.record):
		return 2
	}
	return 3
}

func asksOnCard(info *sessionInfo) bool {
	p := info.PendingSummary
	return p != nil && (p.Kind == pendingQuestion || p.Kind == pendingAskDoc && info.Card.Expert)
}

func setCardShown(infos []sessionInfo) {
	shown := map[string]int{}
	for i := range infos {
		info := &infos[i]
		if info.Card == nil || !ofCard(info, info.Card.ID) {
			continue
		}
		if best, ok := shown[info.Card.ID]; !ok || cardBefore(info, &infos[best]) {
			shown[info.Card.ID] = i
		}
	}
	for i := range infos {
		if infos[i].Kind != "" || infos[i].Card == nil {
			continue
		}
		best, ok := shown[infos[i].Card.ID]
		infos[i].CardShown = ok && best == i
	}
}
