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
	credit   time.Duration
	updated  time.Time
	reserved int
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
	if entry.reserved == bucketCapacity {
		return b.interval
	}
	return max(0, time.Duration(entry.reserved+1)*b.interval-b.credit(entry, now))
}

func (b buckets[K]) makeRoom(key K, now time.Time) bool {
	if _, exists := b.entries[key]; exists || len(b.entries) < bucketLimit {
		return true
	}
	var fullest K
	best := time.Duration(-1)
	for candidate, value := range b.entries {
		if value.reserved != 0 {
			continue
		}
		available := b.credit(value, now)
		if available > best {
			fullest, best = candidate, available
		}
		if best == bucketCapacity*b.interval {
			break
		}
	}
	if best < 0 {
		return false
	}
	delete(b.entries, fullest)
	return true
}

func (b buckets[K]) reserve(key K, now time.Time) {
	entry, exists := b.entries[key]
	if !exists {
		entry = bucket{credit: bucketCapacity * b.interval, updated: now}
	}
	entry.reserved++
	b.entries[key] = entry
}

func (b buckets[K]) settle(key K, now time.Time, failed bool) {
	entry := b.entries[key]
	entry.reserved--
	if failed {
		entry.credit = max(0, b.credit(entry, now)-b.interval)
		entry.updated = now
	}
	if entry.reserved == 0 && b.credit(entry, now) == bucketCapacity*b.interval {
		delete(b.entries, key)
	} else {
		b.entries[key] = entry
	}
}

func (b buckets[K]) fail(key K, now time.Time) {
	if !b.makeRoom(key, now) {
		return
	}
	b.reserve(key, now)
	b.settle(key, now, true)
}

func (b buckets[K]) sweep(now time.Time) {
	for key, entry := range b.entries {
		if entry.reserved == 0 && b.credit(entry, now) == bucketCapacity*b.interval {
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

// Reserve admits a check against both buckets in one operation. The returned
// callback must be called on every exit. Only failed checks consume credit.
func (l *Limiter) Reserve(ip netip.Addr, username string) (finish func(failed bool), retry time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	ip, username = addressKey(ip), strings.ToLower(username)
	now := l.now()
	l.sweep(now)
	retry = l.ips.wait(ip, now)
	if username != "" {
		retry = max(retry, l.names.wait(username, now))
	}
	if retry > 0 {
		return nil, retry
	}
	if !l.ips.makeRoom(ip, now) {
		return nil, l.ips.interval
	}
	if username != "" && !l.names.makeRoom(username, now) {
		return nil, l.names.interval
	}
	l.ips.reserve(ip, now)
	if username != "" {
		l.names.reserve(username, now)
	}
	var once sync.Once
	return func(failed bool) {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			now := l.now()
			l.ips.settle(ip, now, failed)
			if username != "" {
				l.names.settle(username, now, failed)
			}
		})
	}, 0
}
