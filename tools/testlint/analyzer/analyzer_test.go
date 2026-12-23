package analyzer_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"clubmate/tools/testlint/analyzer"
)

func TestFixedSleep(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), analyzer.Analyzer, "clubmate/r1")
}
