package macui_test

const permissionScript = `{"prompt": [{"match": "Wait", "permission": {"toolCall": {"toolCallId": "x1", "title": "go test ./...", "kind": "execute", "status": "pending", "rawInput": {"command": "go test ./..."}},
  "options": [{"optionId": "allow", "name": "Yes", "kind": "allow_once"}, {"optionId": "reject", "name": "No", "kind": "reject_once"}]}}]}`
