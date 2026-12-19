package store

import "testing"

func TestPreviousRolledBackVersionRestoresV1(t *testing.T) {
	next := PreviousRolledBackVersion(2, []int32{1})
	if next == nil || *next != 1 {
		t.Fatalf("rollback target = %v", next)
	}
	if PreviousRolledBackVersion(1, nil) != nil {
		t.Fatal("first version rolled back to a phantom predecessor")
	}
	next = PreviousRolledBackVersion(3, []int32{1, 2})
	if next == nil || *next != 2 {
		t.Fatalf("newest predecessor = %v", next)
	}
}
