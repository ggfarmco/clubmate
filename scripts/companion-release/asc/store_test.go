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

func TestValidateRequiresIdentityAndRefusesExclusionsWithoutAllTerritories(t *testing.T) {
	ok := store{BundleID: "a.b", Version: "1.0", Locale: "en-US", AllTerritories: true, ExcludedTerritories: []string{"CHN"}}
	require.NoError(t, ok.validate())

	err := store{ExcludedTerritories: []string{"CHN"}}.validate()
	require.ErrorContains(t, err, "bundleId is required")
	require.ErrorContains(t, err, "version is required")
	require.ErrorContains(t, err, "locale is required")
	require.ErrorContains(t, err, "excludedTerritories needs allTerritories")
}
