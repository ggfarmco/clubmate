package contract

import (
	"os"
	"strings"
)

const MCPToolsEnv = "CLUBMATE_MCP_TOOLS"

func MCPToolsFromEnv() (tools []string, limited bool) {
	list, limited := os.LookupEnv(MCPToolsEnv)
	return strings.FieldsFunc(list, func(r rune) bool { return r == ',' }), limited
}
