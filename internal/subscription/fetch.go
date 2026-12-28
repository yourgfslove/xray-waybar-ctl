package subscription

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// FetchTimeout caps a single GET. Callers can also pass a context.
const FetchTimeout = 15 * time.Second

// Fetch downloads the raw subscription body. The caller is expected to
// pass the body to Parse — fetch and parse are split so a stale cache
// can be served when the network is unreachable.
//
// hwid, when non-empty, is sent as the X-HWID header. Remnawave-style
// panels gate the real server list behind this; without it the panel
// returns a placeholder URI pointing at 0.0.0.0:1 with an instructional
// fragment, which would silently produce a broken cache.
func Fetch(ctx context.Context, rawURL, hwid string) ([]byte, error) {
	return fetch(ctx, rawURL, hwid, false)
}

// FetchProfiles asks the same HTTPS subscription for the optional Xray
// JSON representation. The supplementary request never follows redirects.
func FetchProfiles(ctx context.Context, rawURL, hwid string) ([]byte, error) {
	return fetch(ctx, rawURL, hwid, true)
}

func fetch(ctx context.Context, rawURL, hwid string, profiles bool) ([]byte, error) {
	timeout := FetchTimeout
	if profiles {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("subscription: invalid URL")
	}
	// Most subscription endpoints care about the User-Agent and refuse
	// generic Go clients with a 403.
	req.Header.Set("User-Agent", "xray-waybar-ctl/1.0")
	if profiles {
		if req.URL.Scheme != "https" {
			return nil, fmt.Errorf("subscription: XHTTP profiles require HTTPS")
		}
		req.Header.Set("User-Agent", "Happ/4.8.0")
	}
	if hwid != "" {
		req.Header.Set("X-HWID", hwid)
	}

	client := &http.Client{CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if profiles || len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		if next.URL.Host != req.URL.Host || next.URL.Scheme != req.URL.Scheme {
			next.Header.Del("X-HWID")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		// http.Client wraps the error with the full subscription token.
		if ctx.Err() != nil {
			return nil, fmt.Errorf("subscription: %w", ctx.Err())
		}
		return nil, fmt.Errorf("subscription: request failed")
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("subscription: HTTP %d", resp.StatusCode)
	}
	const maxBody = 4 << 20 // 4 MiB is more than enough for any subscription
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("subscription: read body: %w", err)
	}
	if len(body) > maxBody {
		return nil, fmt.Errorf("subscription: response exceeds 4 MiB")
	}
	return body, nil
}
