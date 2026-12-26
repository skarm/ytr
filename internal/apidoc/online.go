package apidoc

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Keep the delimiter after a complete renderer revision. A numeric prefix
// of a longer query value is part of the reviewed content.
var revisionQueryPattern = regexp.MustCompile(`[?&]revision=r[0-9]+($|[#&\s)"'<>])`)

// Fetcher retrieves a public documentation page.
type Fetcher func(context.Context, string) ([]byte, error)

// HTTPFetcher returns a Fetcher that reads public documents with a 4 MiB per-document bound.
func HTTPFetcher(client *http.Client) Fetcher {
	return func(ctx context.Context, address string) ([]byte, error) {
		const maxAttempts = 3

		for attempt := 1; ; attempt++ {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
			if err != nil {
				return nil, err
			}

			response, err := client.Do(req)
			if err != nil {
				return nil, err
			}

			if response.StatusCode == http.StatusOK {
				return readDocument(response.Body)
			}

			_ = response.Body.Close()

			statusErr := fmt.Errorf("documentation returned HTTP %d", response.StatusCode)
			if attempt == maxAttempts || (response.StatusCode != http.StatusTooManyRequests && response.StatusCode != http.StatusServiceUnavailable) {
				return nil, statusErr
			}

			delay, ok := retryDelay(response.Header.Get("Retry-After"), time.Duration(attempt)*time.Second)
			if !ok {
				return nil, fmt.Errorf("%w (Retry-After exceeds 30 seconds)", statusErr)
			}

			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			}
		}
	}
}

func retryDelay(header string, fallback time.Duration) (time.Duration, bool) {
	const maxDelay = 30 * time.Second

	header = strings.TrimSpace(header)
	if seconds, err := strconv.ParseUint(header, 10, 64); err == nil || errors.Is(err, strconv.ErrRange) {
		if seconds > uint64(maxDelay/time.Second) {
			return 0, false
		}

		return time.Duration(seconds) * time.Second, true
	}

	if date, err := http.ParseTime(header); err == nil {
		delay := max(time.Until(date), 0)
		return delay, delay <= maxDelay
	}

	return fallback, true
}

func readDocument(body io.ReadCloser) ([]byte, error) {
	defer func() { _ = body.Close() }()

	const limit = 4 << 20

	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}

	if len(data) > limit {
		return nil, errors.New("documentation exceeds 4 MiB")
	}

	return data, nil
}

// ContentDigest ignores only the documentation renderer's revision query suffix.
// Pinned and live pages have identical text but different link presentation.
// The source inventory also retains the original, unnormalized SHA-256.
func ContentDigest(body []byte) string {
	canonical := revisionQueryPattern.ReplaceAll(body, []byte("$1"))
	return fmt.Sprintf("%x", sha256.Sum256(canonical))
}
