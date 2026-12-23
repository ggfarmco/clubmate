package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFailedRunNamesItsCause(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		output   string
		tests    []failedName
		packages []string
		shows    string
	}{
		{
			name:     "panic",
			output:   "--- FAIL: TestP (0.00s)\npanic: nil map [recovered]\n\ngoroutine 1 [running]:\nFAIL\tm/p\t0.1s\nFAIL\n",
			tests:    []failedName{{Package: "m/p", Name: "TestP"}},
			packages: []string{"m/p"},
			shows:    "panic: nil map",
		},
		{
			name:     "go timeout",
			output:   "ok  \tm/a\t0.1s\npanic: test timed out after 14m0s\n\trunning tests:\n\t\tTestHang (14m0s)\nFAIL\tm/t\t840s\nFAIL\n",
			packages: []string{"m/t"},
			shows:    "TestHang (14m0s)",
		},
		{
			name:     "build error in a dependency",
			output:   "# m/dep\ndep/a.go:3:5: undefined: x\nok  \tm/a\t0.1s\nFAIL\tm/user [build failed]\nFAIL\n",
			packages: []string{"m/user [build failed]"},
			shows:    "dep/a.go:3:5: undefined: x",
		},
		{
			name:   "failure quoted in a log",
			output: "--- FAIL: TestOuter (0.00s)\n    a_test.go:4: got:\n        --- FAIL: TestInner (0.00s)\nFAIL\nFAIL\tm/o\t0.1s\nFAIL\n",
			tests:  []failedName{{Package: "m/o", Name: "TestOuter"}},
			shows:  "a_test.go:4: got:",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var log testLog
			for line := range strings.Lines(tt.output) {
				log.add(strings.TrimSuffix(line, "\n"))
			}
			log.finish()

			assert.Equal(t, tt.tests, log.tests)
			assert.Equal(t, tt.packages, log.packages)
			assert.Contains(t, log.output(testReplyLimit), tt.shows)
		})
	}
}
