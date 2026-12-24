package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

const callerPrefix = "tc_"

type owner struct {
	caller string
	opener string
}

func userOwner() owner {
	return owner{caller: callerPrefix + rand.Text()}
}

func (o owner) byAgent() bool { return o.caller == "" }

func (r record) owner() owner {
	if r.Caller == "" && r.Opener == "" && !r.ByAgent {
		return userOwner()
	}
	return owner{caller: r.Caller, opener: r.Opener}
}

func (o owner) env(ctx context.Context, h *pluginsdk.Host, workspaceID string) []string {
	args := secretsapi.SessionToken(o.opener)
	switch {
	case o.caller != "":
		args = secretsapi.TokenArgs{Kind: secretsapi.CallerTerminal, ID: o.caller}
	case o.opener == "":
		return nil
	}
	env, err := secretsapi.Env(ctx, h, workspaceID, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "terminals: secrets caller token:", err)
	}
	out := make([]string, 0, len(env))
	for name, value := range env {
		out = append(out, name+"="+value)
	}
	return out
}
