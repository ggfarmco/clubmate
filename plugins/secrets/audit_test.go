package main

import (
	"github.com/stretchr/testify/require"
)

func (e *testEnv) records(args map[string]any) []Record {
	e.t.Helper()
	var reply auditReply
	require.NoError(e.t, e.user("secrets.audit", args, &reply))
	return reply.Records
}
