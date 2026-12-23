package main

const (
	cardsPerAll   = "all"
	cardsPerBoard = "board"
)

type agentLoad struct {
	Total  int
	Boards map[string]int
	Cards  []string
	Shut   bool
}

type loads map[Address]agentLoad

func (l loads) add(agent Address, board, card string) {
	load := l[agent]
	if load.Boards == nil {
		load.Boards = map[string]int{}
	}
	load.Total++
	load.Boards[liveBoard(board)]++
	load.Cards = append(load.Cards, card)
	l[agent] = load
}

func (l loads) drop(agent Address, board string) {
	load := l[agent]
	if load.on(board) == 0 {
		return
	}
	load.Total--
	load.Boards[liveBoard(board)]--
	l[agent] = load
}

func (l loads) shut(agent Address) {
	load := l[agent]
	load.Shut = true
	l[agent] = load
}

func (l agentLoad) on(board string) int { return l.Boards[liveBoard(board)] }

func (ag Agent) slots() int { return max(1, ag.CardsAtOnce) }

func (ag Agent) eachBoard() bool { return ag.CardsPer == cardsPerBoard }

func freeSlots(ag Agent, l agentLoad, board string) int {
	switch {
	case l.Shut:
		return 0
	case ag.eachBoard():
		return max(0, min(ag.slots()-l.on(board), maxCardsAtOnce-l.Total))
	}
	return max(0, ag.slots()-l.Total)
}

func mayTake(ag Agent, l agentLoad, board string) bool { return freeSlots(ag, l, board) > 0 }

func boardFills(ag Agent, l agentLoad) bool { return ag.eachBoard() && l.Total < maxCardsAtOnce }

func atMost(ag Agent, boards int) int {
	if ag.eachBoard() {
		return min(maxCardsAtOnce, ag.slots()*max(1, boards))
	}
	return ag.slots()
}

func mayAnswer(ag Agent, l, answers agentLoad, board string) bool {
	firstHere := ag.eachBoard() && answers.on(board) == 0 && l.Total < maxCardsAtOnce
	return answers.Total == 0 || firstHere || mayTake(ag, l, board)
}
