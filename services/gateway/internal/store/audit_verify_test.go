package store

import "testing"

func TestAuditEntryHashIsStableAndSensitive(t *testing.T) {
	first := AuditEntryHash(1, "gateway", "route.created", "route", "abc", `{"slug": "orders"}`, "", "2026-12-19T12:00:00.000000Z")
	again := AuditEntryHash(1, "gateway", "route.created", "route", "abc", `{"slug": "orders"}`, "", "2026-12-19T12:00:00.000000Z")
	if first != again || len(first) != 64 {
		t.Fatalf("hash = %s", first)
	}
	changed := AuditEntryHash(1, "gateway", "route.created", "route", "abc", `{"slug": "other"}`, "", "2026-12-19T12:00:00.000000Z")
	if changed == first {
		t.Fatal("metadata change did not change the hash")
	}
}
