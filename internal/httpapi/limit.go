package httpapi

import (
	"sync"
	"time"
)

// В течение минуты разрешаем до 10 попыток входа с одного IP.
// Общий лимит также сдерживает нагрузку, если попытки идут с разных адресов.
type attemptLimiter struct {
	mu          sync.Mutex
	windowStart time.Time
	counts      map[string]int
	total       int
}

func (l *attemptLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.windowStart) >= time.Minute {
		clear(l.counts)
		l.total = 0
		l.windowStart = now
	}
	if l.total >= 120 || l.counts[key] >= 10 {
		return false
	}
	l.total++
	l.counts[key]++
	return true
}
