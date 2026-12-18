package security

import "testing"

func TestValidateDownstreamURL(t *testing.T) {
	if err := ValidateDownstreamURL("http://127.0.0.1:8081/webhooks/orders", true); err != nil {
		t.Fatalf("dev loopback: %v", err)
	}
	if err := ValidateDownstreamURL("http://127.0.0.1:8081/webhooks/orders", false); err == nil {
		t.Fatal("production accepted loopback")
	}
	if err := ValidateDownstreamURL("http://demo-consumer:8081/webhooks/orders", true); err != nil {
		t.Fatalf("dev service name: %v", err)
	}
	if err := ValidateDownstreamURL("http://10.1.2.3/hook", false); err == nil {
		t.Fatal("production accepted a private address")
	}
	if err := ValidateDownstreamURL("http://169.254.169.254/latest/meta-data", true); err == nil {
		t.Fatal("link-local metadata address was allowed")
	}
	if err := ValidateDownstreamURL("ftp://example.com/hook", true); err == nil {
		t.Fatal("ftp was allowed")
	}
	if err := ValidateDownstreamURL("http:///hook", true); err == nil {
		t.Fatal("empty host was allowed")
	}
	if err := ValidateDownstreamURL("https://user:pass@example.com/hook", false); err == nil {
		t.Fatal("userinfo was allowed")
	}
}
