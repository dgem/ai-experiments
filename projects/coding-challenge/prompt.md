You are an expert Go developer. Implement a rate limiter library that satisfies
the following specification. Your implementation must be thread-safe, support
multiple strategies, and handle edge cases gracefully.

## Interface

```go
type RateLimiter interface {
    Allow() bool
    AllowN(n int) bool
    Reset(key string) error
    Stats(key string) (count int, resetAt time.Time, err error)
    Close() error
}
```

## Strategies

Implement three strategies via a Config struct:

```go
type Config struct {
    Strategy string        // "fixed", "sliding", "token"
    Limit    int           // max requests per window
    Window   time.Duration // window size (fixed/sliding)
    Rate     float64       // tokens per second (token bucket)
    Burst    int           // bucket capacity (token bucket)
}
```

**Fixed Window**: Count requests in fixed time windows. When the window expires,
the counter resets.

**Sliding Window Log**: Store timestamps of all requests. More accurate than
fixed window but uses more memory. Automatically evicts old timestamps.

**Token Bucket**: Tokens are added at a fixed rate. Bucket has a maximum
capacity. Requests consume tokens; if insufficient, request is denied.

## Edge Cases

- AllowN(0) returns true (no-op).
- AllowN(-1) returns false (invalid).
- AllowN(n) where n > Limit returns false.
- Reset on non-existent key is a no-op (not an error).
- Stats on non-existent key returns (0, zero time, nil error).
- Concurrent access must not panic or corrupt state.

## Memory Management

- Implement automatic cleanup of expired keys.
- Close() stops background cleanup.
- Cleanup must not block Allow() calls.

## Constructor

```go
func NewRateLimiter(cfg Config) (RateLimiter, error)
```

Return an error for invalid strategy or configuration.

## Requirements

1. All tests in ratelimiter_test.go must pass.
2. Code must be race-free under `go test -race`.
3. Handle edge cases gracefully.
4. No unbounded memory growth.
5. Clear, well-commented implementation.

Write the complete implementation in a single file ratelimiter.go. Include
appropriate comments explaining your design decisions.
