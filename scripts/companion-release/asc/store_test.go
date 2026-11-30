package main

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRepoStoreLeavesOutChinaMainlandOnly(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	s, err := loadStore(filepath.Join(filepath.Dir(file), "..", "store.json"))
	require.NoError(t, err)
	require.False(t, s.available("CHN"))
	require.True(t, s.available("USA"))
	require.True(t, s.available("HKG"))
}
