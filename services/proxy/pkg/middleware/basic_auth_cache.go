package middleware

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"time"

	userv1beta1 "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	"github.com/jellydator/ttlcache/v3"
)

// BasicAuthCache keeps the result of successful basic auth verifications for a short time, so that
// repeated requests with the same credentials skip the expensive password hash in the identity tier.
// Only successes are cached: a wrong password is always verified again. Entries are not extended on
// hit, so a password change or a disabled account takes effect at most one TTL later.
// The key is an HMAC of login and password with a random per-process key: the cache never holds
// passwords nor hashes that could be guessed offline.
type BasicAuthCache struct {
	key   []byte
	cache *ttlcache.Cache[string, *userv1beta1.User]
}

// NewBasicAuthCache returns a cache with the given TTL and capacity, or nil (no cache) if ttl <= 0.
func NewBasicAuthCache(ttl time.Duration, capacity uint64) *BasicAuthCache {
	if ttl <= 0 {
		return nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil
	}
	c := ttlcache.New[string, *userv1beta1.User](
		ttlcache.WithTTL[string, *userv1beta1.User](ttl),
		ttlcache.WithCapacity[string, *userv1beta1.User](capacity),
		ttlcache.WithDisableTouchOnHit[string, *userv1beta1.User](),
	)
	go c.Start()
	return &BasicAuthCache{key: key, cache: c}
}

func (c *BasicAuthCache) id(login, password string) string {
	mac := hmac.New(sha256.New, c.key)
	mac.Write([]byte(login))
	mac.Write([]byte{0})
	mac.Write([]byte(password))
	return string(mac.Sum(nil))
}

// Get returns the cached user for these credentials, or nil.
func (c *BasicAuthCache) Get(login, password string) *userv1beta1.User {
	if c == nil {
		return nil
	}
	if item := c.cache.Get(c.id(login, password)); item != nil {
		return item.Value()
	}
	return nil
}

// Set caches a successful verification.
func (c *BasicAuthCache) Set(login, password string, user *userv1beta1.User) {
	if c == nil || user == nil {
		return
	}
	c.cache.Set(c.id(login, password), user, ttlcache.DefaultTTL)
}
