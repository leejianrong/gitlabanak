package api

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// limiter is a token bucket per key: a burst of up to perMinute requests, refilled evenly over a minute.
type limiter struct {
	perMinute int
	now       func() time.Time
	mu        sync.Mutex
	buckets   map[string]*bucket
}

type bucket struct {
	level float64
	last  time.Time
}

// allow takes one request from key's bucket. If there is none it says how long until there is.
func (l *limiter) allow(key string) (bool, time.Duration) {
	if l.perMinute <= 0 {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if l.buckets == nil {
		l.buckets = map[string]*bucket{}
	}
	if len(l.buckets) > 10000 { // forget keys whose bucket has refilled; they behave the same as new ones
		for k, b := range l.buckets {
			if now.Sub(b.last) > time.Minute {
				delete(l.buckets, k)
			}
		}
	}
	rate := float64(l.perMinute) / 60 // per second
	b := l.buckets[key]
	if b == nil {
		b = &bucket{level: float64(l.perMinute), last: now}
		l.buckets[key] = b
	}
	b.level = math.Min(float64(l.perMinute), b.level+now.Sub(b.last).Seconds()*rate)
	b.last = now
	if b.level >= 1 {
		b.level--
		return true, 0
	}
	return false, time.Duration((1 - b.level) / rate * float64(time.Second))
}

// clientIP is the caller's address. Behind a proxy (an external URL is set) every connection comes from
// the proxy, so the address it appended to X-Forwarded-For is the one that counts.
func (s *Server) clientIP(r *http.Request) string {
	if s.external != nil {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			return strings.TrimSpace(xff[strings.LastIndex(xff, ",")+1:])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// credential is the token a request presents, hashed so the limiter never holds it. Runner routes
// carry theirs in the body, so they are limited by address only.
func credential(r *http.Request) string {
	tok := r.Header.Get("PRIVATE-TOKEN")
	if tok == "" {
		tok = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	if _, pass, ok := r.BasicAuth(); ok {
		tok = pass
	}
	if tok == "" {
		return ""
	}
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:8])
}

// limit answers 429 with Retry-After when a client address or a token has used up its bucket.
func (s *Server) limit(next http.Handler) http.Handler {
	if s.cfg.RatePerToken <= 0 && s.cfg.RatePerIP <= 0 {
		return next
	}
	byIP := &limiter{perMinute: s.cfg.RatePerIP, now: s.now}
	byToken := &limiter{perMinute: s.cfg.RatePerToken, now: s.now}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isProbe(r.URL.Path) {
			ok, wait := byIP.allow(s.clientIP(r))
			if cred := credential(r); ok && cred != "" {
				ok, wait = byToken.allow(cred)
			}
			if !ok {
				s.limited.Add(1)
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
				writeJSON(w, http.StatusTooManyRequests, map[string]string{"message": "Retry later"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
