package account

import (
	"fmt"
	"net/netip"
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	now := time.Unix(100, 0)
	limiter := NewLimiter(func() time.Time { return now })
	ip := netip.MustParseAddr("192.0.2.1")
	mapped := netip.MustParseAddr("::ffff:" + ip.String())
	other := netip.MustParseAddr("192.0.2.2")
	for range 10 {
		limiter.Fail(ip, "Name")
	}
	for _, tc := range []struct {
		ip   netip.Addr
		name string
		wait time.Duration
	}{
		{mapped, "", 6 * time.Second},
		{other, "NAME", time.Minute},
		{other, "different", 0},
	} {
		if wait, ok := limiter.Allow(tc.ip, tc.name); wait != tc.wait || ok != (tc.wait == 0) {
			t.Errorf("Allow(%v, %q) = %v, %v", tc.ip, tc.name, wait, ok)
		}
	}
	now = now.Add(time.Minute)
	if _, ok := limiter.Allow(ip, "name"); !ok {
		t.Fatal("both buckets should have refilled")
	}
	v6 := netip.MustParseAddr("2001:db8:1::1")
	for range 10 {
		limiter.Fail(v6, "")
	}
	if _, ok := limiter.Allow(netip.MustParseAddr("2001:db8:1::2"), ""); ok {
		t.Fatal("addresses in the same /64 should share a bucket")
	}
}

func TestLimiterCapacity(t *testing.T) {
	limiter := NewLimiter(time.Now)
	ip := netip.MustParseAddr("192.0.2.1")
	for range 10 {
		limiter.Fail(ip, "limited")
	}
	for i := range bucketLimit {
		limiter.Fail(ip, fmt.Sprint(i))
	}
	if len(limiter.names.entries) != bucketLimit {
		t.Fatal("name map exceeded its limit")
	}
	if _, ok := limiter.Allow(netip.MustParseAddr("192.0.2.2"), "limited"); ok {
		t.Fatal("eviction must retain the emptiest bucket")
	}
}

func TestLimiterConcurrentReservation(t *testing.T) {
	now := time.Unix(100, 0)
	for _, sameIP := range []bool{false, true} {
		limiter := NewLimiter(func() time.Time { return now })
		admitted := make(chan func(bool), 20)
		start := make(chan struct{})
		for i := range 20 {
			go func() {
				<-start
				ip := netip.AddrFrom4([4]byte{192, 0, 2, byte(i + 1)})
				name := "shared"
				if sameIP {
					ip = netip.MustParseAddr("192.0.2.1")
					name = fmt.Sprint(i)
				}
				finish, _ := limiter.Reserve(ip, name)
				admitted <- finish
			}()
		}
		close(start)
		var reservations []func(bool)
		for range 20 {
			if finish := <-admitted; finish != nil {
				reservations = append(reservations, finish)
			}
		}
		if len(reservations) != 10 {
			t.Fatalf("admitted %d requests, want 10 (same IP: %v)", len(reservations), sameIP)
		}
		for _, finish := range reservations[:9] {
			finish(true)
			finish(false)
		}
		// Release the last reservation without charging a successful or canceled check.
		reservations[9](false)
		ip, name := netip.MustParseAddr("192.0.2.1"), "new"
		if !sameIP {
			ip, name = netip.MustParseAddr("192.0.2.99"), "SHARED"
		}
		finish, _ := limiter.Reserve(ip, name)
		if finish == nil {
			t.Fatal("released reservation consumed credit")
		}
		finish(true)
		if excess, retry := limiter.Reserve(ip, name); excess != nil || retry <= 0 {
			t.Fatalf("failed reservation did not consume credit: retry %v", retry)
		}
	}
}
