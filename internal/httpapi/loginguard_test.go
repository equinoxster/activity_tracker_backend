package httpapi

import (
	"testing"
	"time"
)

func newTestGuard() (*LoginGuard, *time.Time) {
	now := time.Date(2026, 7, 12, 12, 0, 0, 0, time.UTC)
	g := NewLoginGuard(func() time.Time { return now })
	return g, &now
}

func TestLoginGuard_IPBlocksAfterFiveRapidFailures(t *testing.T) {
	g, now := newTestGuard()
	for i := 0; i < 4; i++ {
		g.RecordFailure("1.2.3.4", "someone")
		*now = now.Add(time.Second)
	}
	if blocked, _ := g.CheckIP("1.2.3.4"); blocked {
		t.Fatal("blocked after only 4 failures")
	}
	g.RecordFailure("1.2.3.4", "someone")
	blocked, retry := g.CheckIP("1.2.3.4")
	if !blocked {
		t.Fatal("not blocked after 5 failures within 60s")
	}
	if retry <= 0 || retry > 15*time.Minute {
		t.Fatalf("bad retry duration: %v", retry)
	}
	// Other IPs unaffected.
	if blocked, _ := g.CheckIP("5.6.7.8"); blocked {
		t.Fatal("unrelated IP blocked")
	}
	// Block expires after 15 minutes.
	*now = now.Add(15*time.Minute + time.Second)
	if blocked, _ := g.CheckIP("1.2.3.4"); blocked {
		t.Fatal("still blocked after the 15-minute window")
	}
}

func TestLoginGuard_SlowFailuresNeverBlockIP(t *testing.T) {
	g, now := newTestGuard()
	for i := 0; i < 10; i++ {
		g.RecordFailure("1.2.3.4", "someone")
		*now = now.Add(61 * time.Second)
	}
	if blocked, _ := g.CheckIP("1.2.3.4"); blocked {
		t.Fatal("blocked despite failures spaced over 60s apart")
	}
}

func TestLoginGuard_AccountBackoffDoublesAndResets(t *testing.T) {
	g, now := newTestGuard()
	for i := 0; i < 4; i++ {
		g.RecordFailure("9.9.9.9", "Okko ")
		*now = now.Add(2 * time.Minute) // rotate slow enough to never trip the IP window
	}
	if locked, _ := g.CheckAccount("okko"); locked {
		t.Fatal("locked after only 4 consecutive failures")
	}
	g.RecordFailure("8.8.8.8", "okko")
	locked, retry := g.CheckAccount("OKKO")
	if !locked || retry > time.Second {
		t.Fatalf("expected 1s lock after 5th failure, got locked=%v retry=%v", locked, retry)
	}
	*now = now.Add(2 * time.Second)
	g.RecordFailure("7.7.7.7", "okko")
	if _, retry := g.CheckAccount("okko"); retry <= time.Second || retry > 2*time.Second {
		t.Fatalf("expected ~2s lock after 6th failure, got %v", retry)
	}
	*now = now.Add(3 * time.Second)
	g.RecordFailure("6.6.6.6", "okko")
	if _, retry := g.CheckAccount("okko"); retry <= 2*time.Second || retry > 4*time.Second {
		t.Fatalf("expected ~4s lock after 7th failure, got %v", retry)
	}
	// Success clears everything for the account.
	*now = now.Add(5 * time.Second)
	g.RecordSuccess("okko")
	if locked, _ := g.CheckAccount("okko"); locked {
		t.Fatal("still locked after successful login")
	}
	g.RecordFailure("5.5.5.5", "okko")
	if locked, _ := g.CheckAccount("okko"); locked {
		t.Fatal("one failure after reset should not lock")
	}
}

func TestLoginGuard_BackoffCapsAt15Minutes(t *testing.T) {
	g, now := newTestGuard()
	for i := 0; i < 30; i++ {
		g.RecordFailure("1.1.1.1", "victim")
		*now = now.Add(16 * time.Minute) // wait out both the IP block and the lock each round
	}
	g.RecordFailure("1.1.1.1", "victim")
	if _, retry := g.CheckAccount("victim"); retry > 15*time.Minute {
		t.Fatalf("lock exceeded the 15-minute cap: %v", retry)
	}
}

func TestLoginGuard_SnapshotListsActiveOnly(t *testing.T) {
	g, now := newTestGuard()
	for i := 0; i < 5; i++ {
		g.RecordFailure("1.2.3.4", "someone")
	}
	ips, accounts := g.Snapshot()
	if len(ips) != 1 || ips[0].IP != "1.2.3.4" {
		t.Fatalf("expected blocked IP in snapshot, got %+v", ips)
	}
	if len(accounts) != 1 || accounts[0].Username != "someone" {
		t.Fatalf("expected locked account in snapshot, got %+v", accounts)
	}
	*now = now.Add(16 * time.Minute)
	ips, accounts = g.Snapshot()
	if len(ips) != 0 || len(accounts) != 0 {
		t.Fatalf("expired entries must vanish from snapshot: %+v %+v", ips, accounts)
	}
}
