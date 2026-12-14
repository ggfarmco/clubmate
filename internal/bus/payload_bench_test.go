package bus

import (
	"encoding/json"
	"strings"
	"testing"
)

func BenchmarkNormalizePayload(b *testing.B) {
	payload := json.RawMessage(`{"session":"agt_1","text":"` + strings.Repeat("x", 4096) + `","items":[1,2,3],"workspace":"prj_1"}`)
	b.ReportAllocs()
	for b.Loop() {
		_, ws, err := normalizePayload(payload)
		if err != nil || ws != "prj_1" {
			b.Fatal(err)
		}
	}
}
