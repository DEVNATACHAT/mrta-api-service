package redis

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"mrta/api-service/internal/adapters"
)

var bangkokLoc = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		return time.FixedZone("Asia/Bangkok", 7*3600)
	}
	return loc
}()

// NextBangkokMidnightUTC returns the next 00:00 Asia/Bangkok expressed in UTC.
func NextBangkokMidnightUTC(now time.Time) time.Time {
	local := now.In(bangkokLoc)
	next := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, bangkokLoc)
	return next.UTC()
}

func bangkokDayKey(now time.Time) string {
	return now.In(bangkokLoc).Format("20060102")
}

// Limiter implements adapters.RateLimiter backed by Redis (with automatic in-memory fallback when RedisURL is empty).
type Limiter struct {
	client *goredis.Client

	mu       sync.Mutex
	rlCounts map[string]int
	aiQ      map[string]int
	aiTok    map[string]int
	idem     map[string]idemEntry
}

type idemEntry struct {
	BodyHash   string    `json:"body_hash"`
	StatusCode int       `json:"status_code"`
	Body       []byte    `json:"body"`
	ExpiresAt  time.Time `json:"expires_at"`
}

func NewLimiter(redisURL string) (adapters.RateLimiter, error) {
	l := &Limiter{
		rlCounts: make(map[string]int),
		aiQ:      make(map[string]int),
		aiTok:    make(map[string]int),
		idem:     make(map[string]idemEntry),
	}
	if redisURL == "" {
		return l, nil
	}
	opt, err := goredis.ParseURL(redisURL)
	if err != nil {
		return nil, err
	}
	l.client = goredis.NewClient(opt)
	return l, nil
}

func (l *Limiter) Health(ctx context.Context) string {
	if l.client == nil {
		return "ok"
	}
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := l.client.Ping(pingCtx).Err(); err != nil {
		return "down"
	}
	return "ok"
}

func (l *Limiter) AllowRequest(ctx context.Context, userID string, limitPerMin int) (bool, int, error) {
	if limitPerMin <= 0 {
		return true, 0, nil
	}
	now := time.Now().UTC()
	minute := now.Format("200601021504")
	key := fmt.Sprintf("rl:%s:%s", userID, minute)
	retryAfter := 60 - now.Second()
	if retryAfter <= 0 {
		retryAfter = 1
	}

	if l.client != nil {
		n, err := l.client.Incr(ctx, key).Result()
		if err == nil {
			if n == 1 {
				_ = l.client.Expire(ctx, key, 65*time.Second).Err()
			}
			return int(n) <= limitPerMin, retryAfter, nil
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.rlCounts[key]++
	return l.rlCounts[key] <= limitPerMin, retryAfter, nil
}

func (l *Limiter) CheckAndReserveAIQuestion(ctx context.Context, userID string, maxPerDay int) (bool, int, error) {
	if maxPerDay <= 0 {
		return true, 0, nil
	}
	now := time.Now().UTC()
	day := bangkokDayKey(now)
	key := fmt.Sprintf("aiq:%s:%s", userID, day)
	ttl := time.Until(NextBangkokMidnightUTC(now))
	if ttl < time.Second {
		ttl = time.Second
	}

	if l.client != nil {
		n, err := l.client.Incr(ctx, key).Result()
		if err == nil {
			if n == 1 {
				_ = l.client.Expire(ctx, key, ttl).Err()
			}
			if int(n) > maxPerDay {
				_ = l.client.Decr(ctx, key).Err()
				return false, int(ttl.Seconds()), nil
			}
			return true, 0, nil
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.aiQ[key] >= maxPerDay {
		return false, int(ttl.Seconds()), nil
	}
	l.aiQ[key]++
	return true, 0, nil
}

func (l *Limiter) RefundAIQuestion(ctx context.Context, userID string) {
	day := bangkokDayKey(time.Now().UTC())
	key := fmt.Sprintf("aiq:%s:%s", userID, day)
	if l.client != nil {
		_ = l.client.Decr(ctx, key).Err()
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.aiQ[key] > 0 {
		l.aiQ[key]--
	}
}

func (l *Limiter) GetAITokensUsedToday(ctx context.Context, userID string) (int, error) {
	day := bangkokDayKey(time.Now().UTC())
	key := fmt.Sprintf("ait:%s:%s", userID, day)
	if l.client != nil {
		v, err := l.client.Get(ctx, key).Int()
		if err == goredis.Nil {
			return 0, nil
		}
		if err == nil {
			return v, nil
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.aiTok[key], nil
}

func (l *Limiter) AddAITokensUsedToday(ctx context.Context, userID string, tokens int) error {
	if tokens <= 0 {
		return nil
	}
	now := time.Now().UTC()
	day := bangkokDayKey(now)
	key := fmt.Sprintf("ait:%s:%s", userID, day)
	ttl := time.Until(NextBangkokMidnightUTC(now))
	if ttl < time.Second {
		ttl = time.Second
	}

	if l.client != nil {
		n, err := l.client.IncrBy(ctx, key, int64(tokens)).Result()
		if err == nil {
			if n == int64(tokens) {
				_ = l.client.Expire(ctx, key, ttl).Err()
			}
			return nil
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.aiTok[key] += tokens
	return nil
}

func (l *Limiter) GetIdempotency(ctx context.Context, scope, key string) (string, int, []byte, bool) {
	fullKey := fmt.Sprintf("idem:%s:%s", scope, key)
	if l.client != nil {
		raw, err := l.client.Get(ctx, fullKey).Bytes()
		if err == nil {
			var e idemEntry
			if json.Unmarshal(raw, &e) == nil {
				return e.BodyHash, e.StatusCode, e.Body, true
			}
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.idem[fullKey]
	if !ok || time.Now().After(e.ExpiresAt) {
		delete(l.idem, fullKey)
		return "", 0, nil, false
	}
	return e.BodyHash, e.StatusCode, e.Body, true
}

func (l *Limiter) SetIdempotency(ctx context.Context, scope, key, bodyHash string, statusCode int, body []byte, ttl time.Duration) {
	fullKey := fmt.Sprintf("idem:%s:%s", scope, key)
	entry := idemEntry{
		BodyHash:   bodyHash,
		StatusCode: statusCode,
		Body:       body,
		ExpiresAt:  time.Now().Add(ttl),
	}
	if l.client != nil {
		if b, err := json.Marshal(entry); err == nil {
			_ = l.client.Set(ctx, fullKey, b, ttl).Err()
			return
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.idem[fullKey] = entry
}

func (l *Limiter) InvalidateGrantCache(ctx context.Context, userID, datasetID string) {
	if l.client != nil {
		_ = l.client.Del(ctx, fmt.Sprintf("grant:%s:%s", userID, datasetID)).Err()
	}
}
