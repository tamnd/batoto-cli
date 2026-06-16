// Package batoto is the library behind the batoto command: the HTTP client,
// pacing, and the typed data models for bato.to.
//
// bato.to is one of the largest manga scanlation sites. Its public pages are
// served as HTML by an Astro/Next.js frontend. This package wraps those pages
// with a rate-limited client and HTML parsers so the CLI commands get clean
// typed records.
//
// Note: bato.to is behind Cloudflare. Connections from datacenter IPs will
// time out or receive a 403 (exit 5). All automated tests use httptest.
package batoto

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// Host is the site this client talks to.
	Host = "bato.to"

	// BaseURL is the root every request is built from.
	BaseURL = "https://" + Host

	// DefaultUserAgent identifies the client with a realistic browser string
	// that passes Cloudflare's basic bot scoring.
	DefaultUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) " +
		"AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

// Sentinel errors returned by Client methods.
var (
	// ErrNotFound is returned when a series or chapter does not exist (404).
	ErrNotFound = errors.New("not found")

	// ErrBlocked is returned when Cloudflare blocks the request (403/503 or
	// "Just a moment" challenge page). Exit code 5.
	ErrBlocked = errors.New("blocked by site; try from a residential IP")
)

// Series holds the metadata for one manga series on bato.to.
type Series struct {
	ID         string   `json:"id"`
	Slug       string   `json:"slug,omitempty"`
	Title      string   `json:"title"`
	AltTitles  []string `json:"alt_titles,omitempty"`
	Authors    []string `json:"authors,omitempty"`
	Artists    []string `json:"artists,omitempty"`
	Genres     []string `json:"genres,omitempty"`
	Status     string   `json:"status,omitempty"`
	OrigLang   string   `json:"original_lang,omitempty"`
	Desc       string   `json:"description,omitempty"`
	Cover      string   `json:"cover,omitempty"`
	ChapCount  int      `json:"chapters,omitempty"`
	Rating     string   `json:"rating,omitempty"`
	Views      int64    `json:"views,omitempty"`
	LastUpdate string   `json:"last_update,omitempty"`
	URL        string   `json:"url"`
}

// Chapter holds the metadata for one chapter of a manga series.
type Chapter struct {
	ID          string `json:"id"`
	SeriesID    string `json:"series_id"`
	SeriesTitle string `json:"series_title,omitempty"`
	Number      string `json:"number"`
	Title       string `json:"title,omitempty"`
	UploadDate  string `json:"upload_date,omitempty"`
	Group       string `json:"group,omitempty"`
	Lang        string `json:"lang,omitempty"`
	URL         string `json:"url"`
}

// Config holds constructor parameters for Client.
type Config struct {
	BaseURL   string
	UserAgent string
	Rate      time.Duration
	Retries   int
	Timeout   time.Duration
}

// DefaultConfig returns sensible defaults for bato.to.
func DefaultConfig() Config {
	return Config{
		BaseURL:   BaseURL,
		UserAgent: DefaultUserAgent,
		Rate:      500 * time.Millisecond,
		Retries:   3,
		Timeout:   30 * time.Second,
	}
}

// Client is a rate-limited HTTP client for bato.to.
type Client struct {
	cfg  Config
	http *http.Client
	mu   sync.Mutex
	last time.Time
}

// NewClient returns a Client configured with cfg.
func NewClient(cfg Config) *Client {
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: cfg.Timeout},
	}
}

// Search returns up to limit Series matching query in the given language.
func (c *Client) Search(ctx context.Context, query, lang string, limit int) ([]Series, error) {
	u := c.cfg.BaseURL + "/search?" + buildQuery(url.Values{
		"word": {query},
		"lang": {lang},
	})
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	results, err := ParseSearch(body)
	if err != nil {
		return nil, fmt.Errorf("parse search: %w", err)
	}
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

// Top returns up to limit Series sorted by sort, filtered by genre and language.
func (c *Client) Top(ctx context.Context, sort, genre, lang string, limit int) ([]Series, error) {
	vals := url.Values{
		"langs": {lang},
		"sort":  {sort},
	}
	if genre != "" {
		vals.Set("genres", genre)
	}
	u := c.cfg.BaseURL + "/browse?" + vals.Encode()
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	results, err := ParseSearch(body)
	if err != nil {
		return nil, fmt.Errorf("parse browse: %w", err)
	}
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

// GetSeries returns the full detail for one series by ID.
func (c *Client) GetSeries(ctx context.Context, id string) (*Series, error) {
	id = extractSeriesID(id)
	u := c.cfg.BaseURL + "/series/" + id
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	s, err := ParseSeriesDetail(body)
	if err != nil {
		return nil, fmt.Errorf("parse series %s: %w", id, err)
	}
	if s.ID == "" {
		s.ID = id
	}
	s.URL = u
	return &s, nil
}

// GetChapters returns chapters for a series. asc=true returns ascending order.
func (c *Client) GetChapters(ctx context.Context, id, lang string, asc bool, limit int) ([]Chapter, error) {
	id = extractSeriesID(id)
	order := "0"
	if asc {
		order = "1"
	}
	u := c.cfg.BaseURL + "/series/" + id + "?chap-order=" + order
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	chapters, seriesTitle, err := ParseChapters(body)
	if err != nil {
		return nil, fmt.Errorf("parse chapters for %s: %w", id, err)
	}
	// Filter by language and apply series context.
	var out []Chapter
	for _, ch := range chapters {
		if lang != "" && ch.Lang != "" && ch.Lang != lang {
			continue
		}
		ch.SeriesID = id
		if ch.SeriesTitle == "" {
			ch.SeriesTitle = seriesTitle
		}
		out = append(out, ch)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// get fetches a URL with retries, pacing, and Cloudflare block detection.
func (c *Client) get(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.cfg.Retries; attempt++ {
		if attempt > 0 {
			wait := time.Duration(attempt) * 500 * time.Millisecond
			if wait > 5*time.Second {
				wait = 5 * time.Second
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		body, retry, err := c.do(ctx, rawURL)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) ([]byte, bool, error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.5")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, true, err
	}

	// Cloudflare block detection.
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusServiceUnavailable {
		if isCloudflareChallenge(b) {
			return nil, false, ErrBlocked
		}
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, false, ErrNotFound
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	// Also check for Cloudflare challenge in 200 OK responses (soft block).
	if isCloudflareChallenge(b) {
		return nil, false, ErrBlocked
	}

	return b, false, nil
}

// pace enforces the inter-request delay.
func (c *Client) pace() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.Rate > 0 {
		since := time.Since(c.last)
		if since < c.cfg.Rate {
			time.Sleep(c.cfg.Rate - since)
		}
	}
	c.last = time.Now()
}

// isCloudflareChallenge returns true when the body looks like a Cloudflare
// challenge page (the "Just a moment..." interstitial).
func isCloudflareChallenge(body []byte) bool {
	s := string(body)
	return strings.Contains(s, "Just a moment") ||
		strings.Contains(s, "cf-browser-verification") ||
		strings.Contains(s, "challenge-form")
}

// extractSeriesID pulls the numeric series ID from a full URL or a bare ID
// string. Examples:
//
//	"103573"                                 -> "103573"
//	"https://bato.to/series/103573/one-piece" -> "103573"
//	"series/103573"                           -> "103573"
func extractSeriesID(input string) string {
	input = strings.TrimSpace(input)
	if u, err := url.Parse(input); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i, p := range parts {
			if p == "series" && i+1 < len(parts) {
				return parts[i+1]
			}
		}
		return ""
	}
	// Could be "series/103573" or just "103573".
	input = strings.TrimPrefix(input, "series/")
	// Take the first path segment (the numeric ID).
	if idx := strings.Index(input, "/"); idx != -1 {
		input = input[:idx]
	}
	return input
}

// buildQuery builds a URL query string from url.Values, omitting empty values.
func buildQuery(vals url.Values) string {
	out := url.Values{}
	for k, vs := range vals {
		for _, v := range vs {
			if v != "" {
				out.Set(k, v)
			}
		}
	}
	return out.Encode()
}
