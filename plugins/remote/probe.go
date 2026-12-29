package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/tunnel"
)

const (
	stepHello        = "hello"
	stepEvents       = "events"
	reasonAppTooOld  = "appTooOld"
	reasonCoreSilent = "coreSilent"

	// The device waits 5 s for the whole answer.
	probeCoreWait     = 3 * time.Second
	maxProbePlugins   = 32
	maxProbeLastError = 500
)

type probeRequest struct {
	tunnel.StreamOpen
	Protocol *int `json:"protocol"`
}

// probe says whether this device would get a line, and which plugins do not run. It only reads: no key is kept,
// no time is saved and no line is open after it. The core is asked only for a device that proved itself.
func (s *server) probe(w http.ResponseWriter, r *http.Request) {
	token, _ := presentedToken(r)
	d, ok := s.devices.byToken(token)
	if !ok {
		refuseToken(w)
		return
	}
	var req probeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, codeInvalidParams, "invalid request body")
		return
	}
	proof := proofWrong
	if l := linkFrom(r.Context()); l != nil && l.ch.Signed(req.Key, d.ID, req.Sign) {
		proof = d.presented(req.Key, "")
	}
	if proof != proofOK {
		refuseProof(w, proof)
		return
	}
	res := tunnel.ProbeResult{Path: streamPath(r), Step: stepHello}
	if req.Protocol != nil && *req.Protocol < contract.ClientProtocolMin {
		res.Reason = reasonAppTooOld
		writeJSON(w, http.StatusOK, res)
		return
	}
	res.Step = stepEvents
	ctx, cancel := context.WithTimeout(r.Context(), probeCoreWait)
	defer cancel()
	list, err := s.backend.Plugins(ctx)
	if err != nil {
		logf("probe: read the plugins: %v", err)
		res.Reason = reasonCoreSilent
	} else {
		res.Plugins = notRunning(list)
	}
	writeJSON(w, http.StatusOK, res)
}

// notRunning keeps what a check needs, small enough for one answer. Which of these states is a fault, the check decides.
func notRunning(list []contract.PluginState) []contract.PluginState {
	out := []contract.PluginState{}
	for _, p := range list {
		if p.State == "running" || p.State == "disabled" || len(out) == maxProbePlugins {
			continue
		}
		if len(p.LastError) > maxProbeLastError {
			p.LastError = strings.ToValidUTF8(p.LastError[:maxProbeLastError], "") + "…"
		}
		out = append(out, p)
	}
	return out
}
