package store_test

import (
	"testing"

	"github.com/kyeotapp/kyeot/internal/store"
)

func TestIdemExpiresAndPrunes(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	const day = 86400
	if r, err := st.ClaimIdem("me", "k", "h", 100, 100-day); r != nil || err != nil {
		t.Fatalf("first claim: %+v %v", r, err)
	}
	st.FinishIdem("me", "k", 100, 201, "application/json", []byte(`{}`))
	if r, _ := st.ClaimIdem("me", "k", "h", 200, 200-day); r == nil || !r.Done || r.Status != 201 {
		t.Fatalf("within a day: %+v", r)
	}
	if r, _ := st.ClaimIdem("me", "k", "h2", 101+day, 101); r != nil {
		t.Fatalf("expired key must be claimable again: %+v", r)
	}
	st.FinishIdem("me", "k", 101+day, 200, "", nil)
	if r, _ := st.ClaimIdem("you", "k", "h", 101+day, 101); r != nil {
		t.Fatalf("another owner shares the key: %+v", r)
	}
	st.ClaimIdem("me", "pending", "h", 102+day, 102)
	if err := st.PruneIdem(0, true); err != nil {
		t.Fatal(err)
	}
	if r, _ := st.ClaimIdem("me", "pending", "h", 103+day, 103); r != nil {
		t.Fatalf("an unfinished claim from a previous process must go on start: %+v", r)
	}
	if r, _ := st.ClaimIdem("me", "k", "h2", 104+day, 104); r == nil {
		t.Fatal("pruning pending must keep finished keys")
	}
}
