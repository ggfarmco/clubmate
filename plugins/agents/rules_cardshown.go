package main

import "cmp"

func namedCardSession(infos []sessionInfo, card, named string) (sessionInfo, bool) {
	byID := map[string]*record{}
	at := -1
	for i, info := range infos {
		if info.Kind != "" {
			continue
		}
		byID[info.ID] = info.record
		if info.ID == named {
			at = i
		}
	}
	if at < 0 {
		return sessionInfo{}, false
	}
	kind, mark := closedGroupOf(infos[at].record, byID)
	return infos[at], kind == closedBoard && mark.Card.WorksOn(card)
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

func ofCard(info *sessionInfo, card string) bool {
	return info.Kind == "" && !info.closed() && !info.isAside() && info.Card != nil && info.Card.ID == card && (!info.Card.Expert || info.NeedsYou)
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
