package main

import (
	"testing"

	"clubmate/internal/testutil/storecontract"
)

func TestStoreContractPendingKinds(t *testing.T) {
	storecontract.Check(t, "./plugins/agents -run StoreContract", "enums-pending-kind.json", storecontract.Marshal(t, pendingKinds))
}

func TestStoreContractPendingKindsListEveryKindSet(t *testing.T) {
	storecontract.SetSites(t, ".", "pendingSummary", "Kind", pendingKinds)
}
