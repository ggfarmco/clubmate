package codex

import (
	"encoding/json"
	"slices"

	"clubmate/plugins/agents/harness"
)

const (
	modeReadOnly = "read-only"
	modeAuto     = "agent"

	askOnRequest = "on-request"
	askNever     = "never"

	reviewUser = "user"
	reviewAuto = "auto_review"

	policyReadOnly  = "readOnly"
	policyWorkspace = "workspaceWrite"
	policyFull      = "dangerFullAccess"
)

type mode struct {
	harness.Mode
	approval, reviewer, policy string
}

// modes keeps the ids and the words of codex-acp: the records and the saved choices of the user name them.
var modes = []mode{
	{harness.Mode{ID: modeReadOnly, Name: "Read-only", Description: "Requires approval to edit files and access the internet."}, askOnRequest, reviewUser, policyReadOnly},
	{harness.Mode{ID: "workspace-write", Name: "Workspace access", Description: "Edit workspace files; ask before writing outside the workspace or accessing the network."}, askOnRequest, reviewUser, policyWorkspace},
	{harness.Mode{ID: modeAuto, Name: "Auto review", Description: "Only ask for actions detected as potentially unsafe"}, askOnRequest, reviewAuto, policyWorkspace},
	{harness.Mode{ID: "agent-full-access", Name: "Full access", Description: "Unrestricted access to the internet and any file on your computer"}, askNever, reviewUser, policyFull},
}

// aloneMode is for a session that nobody watches: it only reads, and what needs an approval fails.
var aloneMode = mode{modes[0].Mode, askNever, reviewUser, policyReadOnly}

var sandboxNames = map[string]string{policyReadOnly: "read-only", policyWorkspace: "workspace-write", policyFull: "danger-full-access"}

func modeByID(id string) (mode, bool) {
	i := slices.IndexFunc(modes, func(m mode) bool { return m.ID == id })
	if i < 0 {
		return mode{}, false
	}
	return modes[i], true
}

// modeOf reads the mode from the settings of an open thread. Settings of no mode become the most careful one.
func modeOf(res openResult) mode {
	var approval string
	_ = json.Unmarshal(res.ApprovalPolicy, &approval)
	for _, m := range modes {
		if m.approval == approval && m.policy == res.Sandbox.Type && (m.reviewer == res.ApprovalsReviewer || approval == askNever) {
			return m
		}
	}
	return modes[0]
}

// opens is the access of a thread that starts. The folders go into its config.
func (m mode) opens() access {
	return access{ApprovalPolicy: m.approval, ApprovalsReviewer: m.reviewer, Sandbox: sandboxNames[m.policy]}
}

// access is the whole mode for an open thread. A part of it would leave the rest of the mode before.
func (m mode) access(roots []string) access {
	no := false
	policy := &sandboxPolicy{Type: m.policy}
	switch m.policy {
	case policyReadOnly:
		policy.NetworkAccess = &no
	case policyWorkspace:
		policy.WritableRoots, policy.NetworkAccess, policy.ExcludeTmpdir, policy.ExcludeTmp = roots, &no, &no, &no
	}
	return access{ApprovalPolicy: m.approval, ApprovalsReviewer: m.reviewer, SandboxPolicy: policy}
}

// modeState offers a session that nobody watches only its own mode.
func modeState(current string, alone bool) *harness.ModeState {
	st := &harness.ModeState{CurrentModeID: current}
	if alone {
		st.AvailableModes = []harness.Mode{aloneMode.Mode}
		return st
	}
	for _, m := range modes {
		st.AvailableModes = append(st.AvailableModes, m.Mode)
	}
	return st
}
