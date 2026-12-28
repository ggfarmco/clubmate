package asking

import "testing"

func TestClaimIsPerRequestAcrossClients(t *testing.T) {
	var f Flows
	release, ok := f.Claim("a", "first")
	if !ok {
		t.Fatal("first claim failed")
	}
	if _, ok = f.Claim("a", "first"); ok {
		t.Fatal("second client claimed the same request")
	}
	if _, ok = f.Claim("a", "second"); !ok {
		t.Fatal("unrelated request blocked")
	}
	release()
	if _, ok = f.Claim("a", "first"); !ok {
		t.Fatal("retry blocked after completion")
	}
}

func TestEmptyPageKeepsWorkspaceReadUntilClose(t *testing.T) {
	var f Flows
	shared := ReadKey{Workspace: "w", Part: "others"}
	done := ReadKey{Workspace: "w", Step: "answered"}
	f.reads.byKey = map[ReadKey]*read{shared: {}, done: {}}
	f.KeepReads("w", []string{})
	if !f.StaleRead(shared) || f.StaleRead(done) {
		t.Fatal("empty page must keep only the workspace read")
	}
	f.KeepReads("w", nil)
	if f.StaleRead(shared) {
		t.Fatal("closed workspace kept its read")
	}
}
