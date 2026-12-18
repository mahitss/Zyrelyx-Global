package security

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"
)

// ErrDownstreamURL means the URL is not safe to store or dial.
var ErrDownstreamURL = errors.New("downstream_url is not allowed")

// ValidateDownstreamURL checks scheme, host, and SSRF targets.
// Loopback, private addresses, and local names are allowed only when allowPrivate is true.
// Link-local addresses, including cloud metadata, are always rejected.
func ValidateDownstreamURL(raw string, allowPrivate bool) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return ErrDownstreamURL
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ErrDownstreamURL
	}
	host := parsed.Hostname()
	if host == "" {
		return ErrDownstreamURL
	}
	return authorizeHost(host, allowPrivate)
}

func authorizeHost(host string, allowPrivate bool) error {
	if ip := net.ParseIP(host); ip != nil {
		return checkIP(ip, allowPrivate)
	}
	localName := isLocalName(host)
	if localName && !allowPrivate {
		return ErrDownstreamURL
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		if localName && allowPrivate {
			return nil
		}
		return ErrDownstreamURL
	}
	for _, ip := range ips {
		if err := checkIP(ip.IP, allowPrivate); err != nil {
			return err
		}
	}
	return nil
}

func checkIP(ip net.IP, allowPrivate bool) error {
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return ErrDownstreamURL
	}
	if ip.IsLoopback() || ip.IsPrivate() {
		if !allowPrivate {
			return ErrDownstreamURL
		}
	}
	return nil
}

func isLocalName(host string) bool {
	folded := strings.ToLower(strings.TrimSuffix(host, "."))
	switch folded {
	case "localhost", "demo-consumer":
		return true
	}
	return strings.HasSuffix(folded, ".local") || strings.HasSuffix(folded, ".internal") || strings.HasSuffix(folded, ".localhost")
}
