package rpc_test

import (
	"fmt"
)

func manifestJSON(id, contributes string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"version":"0.1.0","protocol":1,"command":["echo"],"contributes":%s}`, id, id, contributes)
}
