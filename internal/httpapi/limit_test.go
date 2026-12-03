package httpapi

import (
	"testing"
	"time"
)

func TestLoginLimit(t *testing.T) {
	limiter := attemptLimiter{counts: make(map[string]int)}
	now := time.Now()
	for i := 0; i < 10; i++ {
		if !limiter.allow("first", now) {
			t.Fatal("допустимая попытка была заблокирована")
		}
	}
	if limiter.allow("first", now) || !limiter.allow("second", now) || !limiter.allow("first", now.Add(time.Minute)) {
		t.Fatal("лимит не разделяет адреса или не сбрасывается через минуту")
	}
}
