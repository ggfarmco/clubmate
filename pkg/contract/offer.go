package contract

import (
	"encoding/json"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/sdui"
)

const (
	CommandAgentsOffer    = cmdid.AgentsOffer
	CommandAgentsOfferEnd = cmdid.AgentsOfferEnd

	OfferOpen           = "editor_open"
	OfferQuickfix       = "editor_quickfix"
	OfferReview         = "editor_nvim_review"
	OfferTerminal       = "terminal_new"
	OfferFocus          = "ui_focus"
	OfferWorktreeSwitch = "git_worktree_switch"
	OfferWorktreeNew    = "git_worktree_new"
	OfferBrowser        = "browser_handoff"
	OfferSecret         = "secrets_request"
	OfferEditor         = "editors_choose"

	HandoffDone    = "done"
	HandoffNoHuman = "no-human"
)

type OfferRequest struct {
	Session string    `json:"session"`
	Tool    string    `json:"tool"`
	Label   string    `json:"label"`
	Detail  string    `json:"detail,omitempty"`
	Args    OfferArgs `json:"args"`
}

type OfferArgs struct {
	Root       string          `json:"root,omitempty"`
	Path       string          `json:"path,omitempty"`
	Line       int             `json:"line,omitempty"`
	Col        int             `json:"col,omitempty"`
	Exists     bool            `json:"exists,omitempty"`
	Title      string          `json:"title,omitempty"`
	Items      json.RawMessage `json:"items,omitempty"`
	Review     string          `json:"review,omitempty"`
	Terminal   string          `json:"terminal,omitempty"`
	Section    string          `json:"section,omitempty"`
	Slot       string          `json:"slot,omitempty"`
	Node       string          `json:"node,omitempty"`
	Route      string          `json:"route,omitempty"`
	Params     sdui.Params     `json:"params,omitempty"`
	Timeout    int             `json:"timeout,omitempty"`
	Plugin     string          `json:"plugin,omitempty"`
	Request    string          `json:"request,omitempty"`
	Base       string          `json:"base,omitempty"`
	Head       string          `json:"head,omitempty"`
	Worktree   string          `json:"worktree,omitempty"`
	For        string          `json:"for,omitempty"`
	Command    string          `json:"command,omitempty"`
	Editor     string          `json:"editor,omitempty"`
	InTerminal bool            `json:"inTerminal,omitempty"`
	Name       string          `json:"name,omitempty"`

	ComparesItself bool `json:"comparesItself,omitempty"`
}

type OfferResult struct {
	Offer string `json:"offer"`
}

type OfferEnd struct {
	Session string `json:"session"`
	Offer   string `json:"offer"`
	Result  string `json:"result"`
}
