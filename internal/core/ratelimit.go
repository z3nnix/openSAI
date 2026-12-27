package core

import (
	"sync"
	"time"
)

type RateLimiter struct {
	mu        sync.Mutex
	softLimit int
	hardLimit int
	window    time.Duration
	lastTime  time.Time
	count     int
}

func NewRateLimiter(softLimit, hardLimit int, window time.Duration) *RateLimiter {
	if window <= 0 {
		window = time.Minute
	}
	return &RateLimiter{
		softLimit: softLimit,
		hardLimit: hardLimit,
		window:    window,
	}
}

func (r *RateLimiter) Allow(now time.Time) (delay time.Duration, ok bool) {
	if r.softLimit <= 0 && r.hardLimit <= 0 {
		return 0, true
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.lastTime.IsZero() && now.Sub(r.lastTime) >= r.window {
		r.count = 0
	}

	if r.hardLimit > 0 && r.count >= r.hardLimit {
		return 0, false
	}

	if r.softLimit > 0 && r.count >= r.softLimit {
		delay = time.Duration(r.count-r.softLimit+1) * time.Second
	}

	r.count++
	r.lastTime = now
	return delay, true
}
