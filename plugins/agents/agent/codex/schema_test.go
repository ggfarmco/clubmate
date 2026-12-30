package codex

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const schemaEnv = "CLUBMATE_TEST_CODEX_SCHEMA"

// TestSchema checks what the adapter sends and reads against the schema of a Codex. Run it before DirectVersion changes: CLUBMATE_TEST_CODEX_SCHEMA=<path of the new codex> go test -run Schema ./plugins/agents/agent/codex.
func TestSchema(t *testing.T) {
	bin := os.Getenv(schemaEnv)
	if bin == "" {
		t.Skip("needs a real Codex in " + schemaEnv)
	}
	dir := t.TempDir()
	out, err := exec.CommandContext(t.Context(), bin, serverArg, "generate-json-schema", "--experimental", "--out", dir).CombinedOutput()
	require.NoError(t, err, string(out))
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		return string(raw)
	}
	requests, notes := read("ClientRequest.json"), read("ServerNotification.json")
	for _, m := range []string{methodInitialize, methodConfigRead, methodModels, methodThreadStart, methodThreadResume, methodThreadFork, methodThreadSet, methodThreadTurns, methodThreadCompact, methodThreadLeave, methodThreadDelete, methodTurnStart, methodTurnSteer, methodTurnInterrupt, methodAccount, methodHooks, methodLimits, methodLogin, methodLoginCancel} {
		assert.Contains(t, requests, `"`+m+`"`)
	}
	for _, m := range []string{noteHookEnd, noteItemStarted, noteItemEnd, "item/agentMessage/delta", "item/reasoning/summaryTextDelta", "item/reasoning/textDelta", "item/commandExecution/outputDelta", "item/autoApprovalReview/started", "item/autoApprovalReview/completed", "turn/started", "turn/completed", "turn/plan/updated", "thread/tokenUsage/updated", "thread/name/updated", "warning", "configWarning", "deprecationNotice", "model/rerouted", noteServer, noteResolved, noteLimits, noteLogin, noteAccount} {
		assert.Contains(t, notes, `"`+m+`"`)
	}
	for _, m := range []string{askCommand, askFileChange, askPermissions, askUser, askMCP} {
		assert.Contains(t, read("ServerRequest.json"), `"`+m+`"`)
	}
	// What the adapter reads of an approval is spread over three requests.
	approvals := read("CommandExecutionRequestApprovalParams.json") + read("FileChangeRequestApprovalParams.json") + read("PermissionsRequestApprovalParams.json")
	for _, field := range namesOf(reflect.TypeFor[approvalParams](), nil) {
		assert.Contains(t, approvals, `"`+field+`"`)
	}
	for _, word := range []string{decisionAccept, decisionSession, decisionPrefix, decisionNetwork, decisionDecline, decisionCancel} {
		assert.Contains(t, read("CommandExecutionRequestApprovalResponse.json"), `"`+word+`"`)
	}
	open := []string{"access", "Cwd", "Model", "Config", "DeveloperInstructions"}
	for name, c := range map[string]struct {
		of     any
		fields []string
	}{
		"ThreadStartParams":          {openParams{}, open},
		"../v2/ThreadStartParams":    {textThreadParams{}, nil},
		"ThreadResumeParams":         {openParams{}, append(open, "ThreadID", "ExcludeTurns")},
		"ThreadForkParams":           {openParams{}, append(open, "ThreadID", "ExcludeTurns")},
		"ThreadStartResponse":        {openResult{}, []string{"Thread", "Model", "Effort", "ApprovalPolicy", "ApprovalsReviewer", "Sandbox"}},
		"ThreadResumeResponse":       {openResult{}, nil},
		"ThreadSettingsUpdateParams": {settingsParams{}, nil},
		"TurnStartParams":            {turnStartParams{}, nil},
		"TurnSteerParams":            {turnSteerParams{}, nil},
		"TurnInterruptParams":        {turnRef{}, nil},
		"HooksListParams":            {hooksParams{}, nil},
		"HookCompletedNotification":  {hookEnd{}, nil},
		"ThreadTurnsListParams":      {turnsListParams{}, nil},

		"../ToolRequestUserInputParams":          {userInputParams{}, nil},
		"../PermissionsRequestApprovalResponse":  {grant{}, nil},
		"../McpServerElicitationRequestResponse": {mcpReply{}, nil},
		"GetAccountRateLimitsResponse":           {limitsResult{}, nil},
		"AccountLoginCompletedNotification":      {loginEnd{}, nil},
	} {
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		require.NoError(t, json.Unmarshal([]byte(read("v2/"+name+".json")), &schema))
		sent := namesOf(reflect.TypeOf(c.of), c.fields)
		for _, field := range sent {
			if field == "sandbox" || field == "sandboxPolicy" {
				// A thread that opens takes the first, an open one the second.
				continue
			}
			assert.Contains(t, schema.Properties, field, name)
		}
		if strings.HasSuffix(name, "Params") && !strings.HasPrefix(name, "../") {
			assert.Subset(t, sent, schema.Required, name)
		}
	}
}

func namesOf(t reflect.Type, only []string) []string {
	var out []string
	for f := range t.Fields() {
		if only != nil && !strings.Contains(" "+strings.Join(only, " ")+" ", " "+f.Name+" ") {
			continue
		}
		if f.Anonymous {
			out = append(out, namesOf(f.Type, nil)...)
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		out = append(out, name)
	}
	return out
}
