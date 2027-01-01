package sdui

import "slices"

// The layouts that a client has for a whole screen.
const (
	LayoutSessions = "sessions"
	LayoutStart    = "start"
	LayoutChat     = "chat"
	LayoutDecision = "decision"
	LayoutRows     = "rows"
	LayoutTasks    = "tasks"
	LayoutTask     = "task"
	LayoutHome     = "home"
	LayoutCard     = "card"

	AfterTab   = "tab"
	AfterOver  = "over"
	AfterFront = "front"

	QueueSection = "section"
	QueueObject  = "object"
)

// ScreenBehaviour is what a client does with a screen beyond drawing its tree. The manifest names it, so a client knows no route by its id.
type ScreenBehaviour struct {
	// Layout is the frame that a client has for this kind of screen. A client that lacks it draws the tree alone.
	Layout string `json:"layout,omitempty"`
	// Panel opens the screen in the panel of documents, over the page in front.
	Panel bool `json:"panel,omitempty"`
	// Beside lets the screen stand next to the page in front, not over it.
	Beside bool `json:"beside,omitempty"`
	// Within is one more section that opens the screen in place when the press comes from there.
	Within string `json:"within,omitempty"`
	// Pushed makes a phone push a sheet as a page.
	Pushed bool `json:"pushed,omitempty"`
	// Short lets a phone show the sheet at the height of its form.
	Short bool `json:"short,omitempty"`
	// After is where the page opens that a sheet made: as the top of its own tab, over the page under the sheet, or in front of each panel.
	After string `json:"after,omitempty"`
	// Focus gives the keyboard to the screen when it opens.
	Focus bool `json:"focus,omitempty"`
	// SearchHere shows the results of a search in place of the list.
	SearchHere bool `json:"searchHere,omitempty"`
	// Queue shows the presses that wait for the computer: those of the section or those of the object.
	Queue string `json:"queue,omitempty"`
	// BackLeaves makes Back of the header leave the screen without a question to the plugin.
	BackLeaves bool `json:"backLeaves,omitempty"`
	// Copies shows the kept copy of a document also when it was kept at another anchor.
	Copies bool `json:"copies,omitempty"`
	// Submits makes the composer send its files and options in one submit.
	Submits bool `json:"submits,omitempty"`
	// Answers is the node that holds the questions of several sessions. Its send button sends all their answers.
	Answers string `json:"answers,omitempty"`
	// Answered makes a client ask, after a refused answer, whether another device gave it.
	Answered bool `json:"answered,omitempty"`
	// Picks keeps the ticks of a plan on the device and sends them with the plan that the user saw.
	Picks bool `json:"picks,omitempty"`
	// Accents shows the picked values of a form in the accent colour.
	Accents bool `json:"accents,omitempty"`
	// Chat is the param with the object that a chat beside the screen is about.
	Chat string `json:"chat,omitempty"`
	// Typed are the params whose value the user types, so a change of one opens no new screen.
	Typed []string `json:"typed,omitempty"`
	// Keeps are the params that change inside the same page: the page keeps the keys and its place.
	Keeps []string `json:"keeps,omitempty"`
	// Once are the params that count for one opening and are not kept in the address.
	Once []string `json:"once,omitempty"`
	// Gone is what a client says when the object of the screen is not there.
	Gone *ScreenGone `json:"gone,omitempty"`
}

type ScreenGone struct {
	Title string `json:"title"`
	Icon  string `json:"icon,omitempty"`
	Text  string `json:"text,omitempty"`
	// Why puts the reason of the plugin in place of Text.
	Why bool `json:"why,omitempty"`
}

// Params are the params that the behaviour names.
func (b ScreenBehaviour) Params() []string {
	names := slices.Concat(b.Typed, b.Keeps, b.Once)
	if b.Chat != "" {
		names = append(names, b.Chat)
	}
	return names
}

// Unknown is the first word of the behaviour that no client reads.
func (b ScreenBehaviour) Unknown() string {
	for _, w := range []struct {
		word  string
		known []string
	}{
		{b.Layout, []string{LayoutSessions, LayoutStart, LayoutChat, LayoutDecision, LayoutRows, LayoutTasks, LayoutTask, LayoutHome, LayoutCard}},
		{b.After, []string{AfterTab, AfterOver, AfterFront}},
		{b.Queue, []string{QueueSection, QueueObject}},
	} {
		if w.word != "" && !slices.Contains(w.known, w.word) {
			return w.word
		}
	}
	return ""
}
