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

func TestStoreContractTranscriptEntryKinds(t *testing.T) {
	kinds := []string{entryUser, entryAgent, entryThought, entryTool, entryPlan, entryPermission, entryElicitation, entryNotice, entryCompaction, entryOpenItems, entryOffer}
	storecontract.Check(t, "./plugins/agents -run StoreContract", "enums-transcript-entry-kind.json", storecontract.Marshal(t, kinds))
}
