# Go Coding Challenge: Rate Limiter Library

Implement a sliding-window rate limiter in Go. The library must be thread-safe,
support multiple strategies, and handle edge cases gracefully.

## Requirements

### 1. Core Interface

```go
type RateLimiter interface {
    // Allow reports whether the current request should be allowed.
    // It must be safe for concurrent use.
    Allow() bool

    // AllowN reports whether n requests should be allowed.
    AllowN(n int) bool

    // Reset clears all state for the given key.
    Reset(key string) error

    // Stats returns current usage statistics for the key.
    Stats(key string) (count int, resetAt time.Time, err error)
}
```

### 2. Strategies

Implement three strategies:

**Fixed Window**: Count requests in fixed time windows (e.g., 1-minute buckets).
- Window size is configurable.
- Requests are counted per window.
- When the window expires, the counter resets.

**Sliding Window Log**: Store timestamps of all requests in a sliding window.
- More accurate than fixed window.
- Uses more memory for high-traffic keys.
- Automatically evicts old timestamps.

**Token Bucket**: Classic token bucket algorithm.
- Tokens are added at a fixed rate.
- Bucket has a maximum capacity.
- Requests consume tokens; if insufficient, request is denied.

### 3. Configuration

```go
type Config struct {
    Strategy   string        // "fixed", "sliding", "token"
    Limit      int           // max requests per window
    Window     time.Duration // window size (for fixed/sliding)
    Rate       float64       // tokens per second (for token bucket)
    Burst      int           // bucket capacity (for token bucket)
}
```

### 4. Edge Cases

- `AllowN(0)` should return true (no-op).
- `AllowN(-1)` should return an error.
- `AllowN(n)` where n > Limit should return false.
- `Reset` on a non-existent key should be a no-op (not an error).
- `Stats` on a non-existent key should return (0, zero time, nil error).
- Concurrent access must not panic or corrupt state.

### 5. Memory Management

- Implement automatic cleanup of expired keys.
- Provide a `Close()` method to stop background cleanup.
- Cleanup should not block `Allow()` calls.

## Test Coverage

Your implementation must pass all tests in `ratelimiter_test.go`. The tests
cover:
- Basic allow/deny behavior for each strategy.
- Window expiration and reset.
- Token bucket refill rate.
- Concurrent access (100 goroutines).
- Edge cases (zero, negative, over-limit).
- Memory cleanup.

## Submission

Submit a single file `ratelimiter.go` that implements the `RateLimiter`
interface and provides a constructor:

```go
func NewRateLimiter(cfg Config) (RateLimiter, error)
```

The file must compile with `go build` and pass `go test -race`.

## Output Location

When using the local-perf tool to benchmark this challenge, model outputs are
written to `projects/coding-challenge/runs/<timestamp>/` (not the challenge
folder itself). This keeps the challenge specification clean and allows
multiple models to be compared side-by-side.

Use `make local-perf-challenge` to run the sweep, or manually:

```sh
bin/local-perf sweep --prompt-file ../coding-challenge/prompt.md \
  --models qwen3.8:27b-mlx,qwen3.6:27b-mlx \
  --max-tokens 4096 --start 262144 --max-start 262144 \
  --out ../projects/coding-challenge/runs
```

Each model's output will be in a separate timestamped directory under `runs/`.

## Evaluation Criteria

1. **Correctness**: All tests pass.
2. **Concurrency safety**: No data races under `-race`.
3. **Edge case handling**: Graceful handling of invalid inputs.
4. **Memory efficiency**: No unbounded growth.
5. **Code clarity**: Readable, well-commented implementation.

## Time Estimate

A competent Go developer should complete this in 2-4 hours. The challenge is
designed to test understanding of:
- Time-based algorithms.
- Concurrent data structures.
- Resource management.
- API design.
