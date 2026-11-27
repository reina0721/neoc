package scheduler

import (
	"testing"
	"time"
)

func TestNormalizeRejectsUnknownUnavailablePolicy(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Tasks = map[string]TaskConfig{"billing.reconcile": {UnavailablePolicy: "fallback"}}
	if _, err := cfg.Normalize(); err == nil {
		t.Fatal("unknown unavailable policy should fail")
	}
}

func TestNormalizeRejectsUnboundedOperationalValues(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxConcurrency = maxConfiguredConcurrency + 1
	if _, err := cfg.Normalize(); err == nil {
		t.Fatal("unbounded max concurrency should fail")
	}
	cfg = DefaultConfig()
	cfg.Coordination.LeaseTTL = maxLeaseTTL + time.Second
	if _, err := cfg.Normalize(); err == nil {
		t.Fatal("unbounded lease ttl should fail")
	}
	cfg = DefaultConfig()
	cfg.Coordination.RenewInterval = 1 << 62
	if _, err := cfg.Normalize(); err == nil {
		t.Fatal("renew interval should not pass the lease safety check by overflowing")
	}
}
