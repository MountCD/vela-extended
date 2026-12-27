package account

import (
	"net/netip"
	"strings"
	"sync"
	"time"
)

const bucketCapacity = 10
const bucketLimit = 10000

type bucket struct {
	credit  time.Duration
	updated time.Time
}

type buckets[K comparable] struct {
	entries  map[K]bucket
	interval time.Duration
}

func (b buckets[K]) credit(entry bucket, now time.Time) time.Duration {
	return min(bucketCapacity*b.interval, entry.credit+max(0, now.Sub(entry.updated)))
}

func (b buckets[K]) wait(key K, now time.Time) time.Duration {
	entry, exists := b.entries[key]
	if !exists {
		return 0
	}
	return max(0, b.interval-b.credit(entry, now))
}

func (b buckets[K]) fail(key K, now time.Time) {
	entry, exists := b.entries[key]
	credit := bucketCapacity * b.interval
	if exists {
		credit = b.credit(entry, now)
	} else if len(b.entries) >= bucketLimit {
		var fullest K
		best := time.Duration(-1)
		for candidate, value := range b.entries {
			available := b.credit(value, now)
			if available > best {
				fullest, best = candidate, available
			}
			if best == bucketCapacity*b.interval {
				break
			}
		}
		delete(b.entries, fullest)
	}
	b.entries[key] = bucket{credit: max(0, credit-b.interval), updated: now}
}

func (b buckets[K]) sweep(now time.Time) {
	for key, entry := range b.entries {
		if b.credit(entry, now) == bucketCapacity*b.interval {
			delete(b.entries, key)
		}
	}
}

// Limiter tracks failed authentication attempts by client address and username.
type Limiter struct {
	mu        sync.Mutex
	now       func() time.Time
	lastSweep time.Time
	ips       buckets[netip.Addr]
	names     buckets[string]
}

// NewLimiter constructs an empty limiter with an injectable clock.
func NewLimiter(now func() time.Time) *Limiter {
	return &Limiter{
		now:   now,
		ips:   buckets[netip.Addr]{entries: make(map[netip.Addr]bucket), interval: 6 * time.Second},
		names: buckets[string]{entries: make(map[string]bucket), interval: time.Minute},
	}
}

func addressKey(ip netip.Addr) netip.Addr {
	ip = ip.Unmap()
	if ip.Is6() {
		return netip.PrefixFrom(ip.WithZone(""), 64).Masked().Addr()
	}
	return ip
}

func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) >= time.Minute {
		l.ips.sweep(now)
		l.names.sweep(now)
		l.lastSweep = now
	}
}

// Allow reports when both applicable buckets can accept a failure.
func (l *Limiter) Allow(ip netip.Addr, username string) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	retry := l.ips.wait(addressKey(ip), now)
	if username != "" {
		retry = max(retry, l.names.wait(strings.ToLower(username), now))
	}
	return retry, retry == 0
}

// Fail charges both applicable buckets for an unsuccessful attempt.
func (l *Limiter) Fail(ip netip.Addr, username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	l.ips.fail(addressKey(ip), now)
	if username != "" {
		l.names.fail(strings.ToLower(username), now)
	}
}
