package store

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestVerifyAuditChainAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("AUDIT_VERIFY_DSN")
	if dsn == "" {
		t.Skip("set AUDIT_VERIFY_DSN to verify the live hash chain")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	opened, err := Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	report, err := opened.VerifyAuditChain(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Valid || report.Checked < 1 || report.BrokenAtID != nil {
		t.Fatalf("report = %+v", report)
	}
}
