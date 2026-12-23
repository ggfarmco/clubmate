package main

import "cmp"

func shownCardSession(infos []sessionInfo, card string) (sessionInfo, bool) {
	var shown sessionInfo
	found := false
	for _, info := range infos {
		if !ofCard(info, card) {
			continue
		}
		if !found || cardBefore(info, shown) {
			shown, found = info, true
		}
	}
	return shown, found
}

func ofCard(info sessionInfo, card string) bool {
	return info.Kind == "" && !info.closed() && !info.isAside() && info.Card != nil && info.Card.ID == card && (!info.Card.Expert || info.NeedsYou)
}

func cardBefore(x, y sessionInfo) bool {
	return cmp.Or(
		cmp.Compare(cardRank(x), cardRank(y)),
		waitOrder(x, y),
		y.CreatedAt.Compare(x.CreatedAt),
		cmp.Compare(x.ID, y.ID),
	) < 0
}

func waitOrder(x, y sessionInfo) int {
	if x.Card.Expert && y.Card.Expert {
		return needSince(x).Compare(needSince(y))
	}
	return needSince(y).Compare(needSince(x))
}

func cardRank(info sessionInfo) int {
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

func asksOnCard(info sessionInfo) bool {
	p := info.PendingSummary
	return p != nil && (p.Kind == pendingQuestion || p.Kind == pendingAskDoc && info.Card.Expert)
}

func setCardShown(infos []sessionInfo) {
	shown := map[string]string{}
	for i := range infos {
		if infos[i].Kind != "" || infos[i].Card == nil {
			continue
		}
		card := infos[i].Card.ID
		if _, ok := shown[card]; !ok {
			pick, _ := shownCardSession(infos, card)
			if shown[card] = ""; pick.record != nil {
				shown[card] = pick.ID
			}
		}
		infos[i].CardShown = shown[card] == infos[i].ID
	}
}
