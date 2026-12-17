package marketparse

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type browserResp struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Price       *struct {
		Amount   string `json:"amount"`
		Currency string `json:"currency"`
	} `json:"price"`
	ImageURL    string `json:"image_url"`
	ImageBase64 string `json:"image_base64"`
	Source      string `json:"source"`
	URL         string `json:"url"`
}

// browserClient timeout is aligned with the HTTP server WriteTimeout (130s):
// a cold marketplace parse through the browser relay may take up to ~90s.
var browserClient = &http.Client{Timeout: 90 * time.Second}

// ParseViaBrowser asks the local browser-parser service (running on a residential
// connection) to render the page and extract product data.
func ParseViaBrowser(rawURL string) (*Parsed, error) {
	return ParseViaBrowserContext(context.Background(), rawURL)
}

// ParseViaBrowserContext is ParseViaBrowser with request-context propagation:
// cancelling ctx (client disconnect / deadline) aborts the relay call.
func ParseViaBrowserContext(ctx context.Context, rawURL string) (*Parsed, error) {
	base := strings.TrimRight(os.Getenv("BROWSER_PARSER_URL"), "/")
	if base == "" {
		return nil, fmt.Errorf("BROWSER_PARSER_URL is not set")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/parse?url="+url.QueryEscape(rawURL), nil)
	if err != nil {
		return nil, err
	}
	resp, err := browserClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("browser parser status %d", resp.StatusCode)
	}
	var br browserResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&br); err != nil {
		return nil, err
	}
	p := &Parsed{
		Title:       strings.TrimSpace(br.Title),
		Description: strings.TrimSpace(br.Description),
		Source:      "browser",
	}
	if strings.Contains(br.Source, "fallback") {
		p.Source = "browser-fallback"
	}
	if br.Price != nil {
		p.PriceAmount = br.Price.Amount
		p.PriceCurrency = br.Price.Currency
	}
	if br.ImageBase64 != "" {
		if data, err := base64.StdEncoding.DecodeString(br.ImageBase64); err == nil && len(data) > 0 {
			p.ImageBytes = data
		}
	}
	if len(p.ImageBytes) == 0 && br.ImageURL != "" {
		if u, err := url.Parse(br.ImageURL); err == nil && (u.Scheme == "http" || u.Scheme == "https") && !isPrivateHost(u.Hostname()) {
			p.ImageBytes = fetchImage(br.ImageURL, rawURL)
		}
	}
	if p.Title == "" {
		return nil, fmt.Errorf("empty title")
	}
	return p, nil
}
