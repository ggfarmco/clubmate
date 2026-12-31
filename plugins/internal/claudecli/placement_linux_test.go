package claudecli

import "testing"

func TestRemoteBaseLinuxFinder(t *testing.T) {
	var f Finder
	f.SetOwn([]string{"/bin/true"})
	if _, err := f.Find(); err != ErrMissing {
		t.Fatal("unplaced helper available", err)
	}
}
