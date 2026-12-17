package marketparse

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestApplyWBCardV2(t *testing.T) {
	body := []byte(`{
		"data": {
			"products": [
				{
					"id": 184456299,
					"name": "Кроссовки Urban",
					"brand": "Nike",
					"sizes": [{"price": {"basic": 299900, "product": 199900}}]
				}
			]
		}
	}`)

	parsed := &Parsed{}
	if !applyWBCard(body, parsed) {
		t.Fatal("applyWBCard returned false")
	}
	if want := "Nike / Кроссовки Urban"; parsed.Title != want {
		t.Fatalf("title = %q, want %q", parsed.Title, want)
	}
	if want := "1999.00"; parsed.PriceAmount != want {
		t.Fatalf("price = %q, want %q", parsed.PriceAmount, want)
	}
	if parsed.PriceCurrency != "RUB" {
		t.Fatalf("currency = %q, want RUB", parsed.PriceCurrency)
	}
}

func TestApplyWBCardSalePriceFallback(t *testing.T) {
	body := []byte(`{"products":[{"id":1,"name":"Товар","brand":"","salePriceU":123450}]}`)
	parsed := &Parsed{}
	if !applyWBCard(body, parsed) {
		t.Fatal("applyWBCard returned false")
	}
	if parsed.Title != "Товар" {
		t.Fatalf("title = %q", parsed.Title)
	}
	if parsed.PriceAmount != "1234.50" {
		t.Fatalf("price = %q, want 1234.50", parsed.PriceAmount)
	}
}

func TestWBasketHost(t *testing.T) {
	cases := []struct {
		vol  int64
		want string
	}{
		{0, "basket-01"},
		{143, "basket-01"},
		{144, "basket-02"},
		{1234, "basket-09"},
		{1515, "basket-10"},
		{1844, "basket-12"},
		{6125, "basket-30"},
	}
	for _, tc := range cases {
		if got := wbBasketHost(tc.vol); got != tc.want {
			t.Errorf("wbBasketHost(%d) = %q, want %q", tc.vol, got, tc.want)
		}
	}
}

func TestNormalizeAmount(t *testing.T) {
	cases := map[string]string{
		"1 299 ₽":      "1299.00",
		"1\u00a0299 ₽": "1299.00",
		"1990":         "1990.00",
		"1990.5":       "1990.50",
		"1 299,90 ₽":   "1299.90",
		"199000":       "1990.00",
		"":             "",
		"цена":         "",
	}
	for raw, want := range cases {
		if got := normalizeAmount(raw); got != want {
			t.Errorf("normalizeAmount(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestOzonIDSku(t *testing.T) {
	id, slug := ozonIDSku("/product/smartfon-apple-iphone-15-128-gb-chernyy-1234567890/")
	if id != "1234567890" {
		t.Fatalf("id = %q", id)
	}
	if slug != "smartfon-apple-iphone-15-128-gb-chernyy" {
		t.Fatalf("slug = %q", slug)
	}

	id, _ = ozonIDSku("/product/1234567890/")
	if id != "1234567890" {
		t.Fatalf("id = %q", id)
	}
}

func TestParseDegradedWhenBrowserFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	t.Setenv("BROWSER_PARSER_URL", srv.URL)

	orig := parseFallback
	parseFallback = func(host string, u *url.URL) *Parsed {
		return &Parsed{Title: "Fallback " + host, Source: "ozon"}
	}
	defer func() { parseFallback = orig }()

	p, err := Parse("https://www.ozon.ru/product/test-123456/")
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if p == nil || p.Title != "Fallback ozon.ru" {
		t.Fatalf("unexpected fallback result: %+v", p)
	}
	if p.BrowserErr == nil {
		t.Fatal("expected BrowserErr on degraded fallback result")
	}
	var browserErr *BrowserParseError
	if !errors.As(p.BrowserErr, &browserErr) {
		t.Fatalf("BrowserErr is %T, want *BrowserParseError", p.BrowserErr)
	}
	if browserErr.Host != "ozon.ru" {
		t.Errorf("BrowserParseError.Host = %q, want ozon.ru", browserErr.Host)
	}
	if !strings.Contains(browserErr.Error(), "500") {
		t.Errorf("BrowserParseError = %q, want status 500 in message", browserErr.Error())
	}
}

func TestParseInvalidURLStillErrors(t *testing.T) {
	if _, err := Parse("not a url"); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("Parse(not a url) error = %v, want ErrInvalidURL", err)
	}
	if _, err := Parse("http://127.0.0.1/product/1/"); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("Parse(private host) error = %v, want ErrInvalidURL", err)
	}
}

func TestIsAliExpressHost(t *testing.T) {
	cases := []struct {
		host string
		want bool
	}{
		{"ali.click", true},
		{"www.ali.click", true},
		{"sp.ali.click", true},
		{"a.b.ali.click", true},
		{"aliexpress.ru", true},
		{"www.aliexpress.ru", true},
		{"m.aliexpress.com", true},
		{"aliexpress.us", true},
		{"notali.click", false},
		{"ali.click.evil.com", false},
		{"evilali.click", false},
		{"click", false},
		{"aliexpress.ru.evil.com", false},
		{"ozon.ru", false},
		{"wildberries.ru", false},
	}
	for _, tc := range cases {
		if got := isAliExpressHost(tc.host); got != tc.want {
			t.Errorf("isAliExpressHost(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

func TestParseAliClickRoutesToBrowser(t *testing.T) {
	cases := []struct {
		url          string
		wantBrowser  bool
		wantFallback string
	}{
		{"https://ali.click/uzpqu19", true, ""},
		{"https://sp.ali.click/uzpqu19", true, ""},
		{"https://notali.click/uzpqu19", false, "notali.click"},
		{"https://ali.click.evil.com/uzpqu19", false, "ali.click.evil.com"},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			var gotURL string
			browserCalls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				browserCalls++
				gotURL = r.URL.Query().Get("url")
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"title":"lilygo T-Embed","price":{"amount":"5999.00","currency":"RUB"},"image_base64":"/9j/2Q==","source":"server-browser"}`))
			}))
			defer srv.Close()
			t.Setenv("BROWSER_PARSER_URL", srv.URL)

			orig := parseFallback
			fallbackHost := ""
			parseFallback = func(host string, u *url.URL) *Parsed {
				fallbackHost = host
				return &Parsed{Title: "Fallback " + host, Source: "generic"}
			}
			defer func() { parseFallback = orig }()

			p, err := Parse(tc.url)
			if err != nil {
				t.Fatalf("Parse(%s): %v", tc.url, err)
			}
			if tc.wantBrowser {
				if browserCalls != 1 {
					t.Fatalf("browser parser calls = %d, want 1", browserCalls)
				}
				if gotURL != tc.url {
					t.Errorf("browser parser url = %q, want %q", gotURL, tc.url)
				}
				if fallbackHost != "" {
					t.Errorf("fallback parser called for host %q, want browser path only", fallbackHost)
				}
				if p.Source != "browser" {
					t.Errorf("source = %q, want browser", p.Source)
				}
				if p.Title != "lilygo T-Embed" {
					t.Errorf("title = %q, want lilygo T-Embed", p.Title)
				}
				if p.PriceAmount != "5999.00" || p.PriceCurrency != "RUB" {
					t.Errorf("price = %q %q, want 5999.00 RUB", p.PriceAmount, p.PriceCurrency)
				}
				if len(p.ImageBytes) < 2 || p.ImageBytes[0] != 0xff || p.ImageBytes[1] != 0xd8 {
					t.Errorf("image bytes = %x, want JPEG magic ffd8", p.ImageBytes)
				}
				if p.BrowserErr != nil {
					t.Errorf("BrowserErr = %v, want nil", p.BrowserErr)
				}
			} else {
				if browserCalls != 0 {
					t.Fatalf("browser parser calls = %d, want 0", browserCalls)
				}
				if fallbackHost != tc.wantFallback {
					t.Errorf("fallback host = %q, want %q", fallbackHost, tc.wantFallback)
				}
				if p.Source != "generic" || p.BrowserErr != nil {
					t.Errorf("result = %+v, want generic fallback without BrowserErr", p)
				}
			}
		})
	}
}

func TestParseAliClickDegradedWhenBrowserFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	t.Setenv("BROWSER_PARSER_URL", srv.URL)

	orig := parseFallback
	parseFallback = func(host string, u *url.URL) *Parsed {
		return &Parsed{Title: "Fallback " + host, Source: "generic"}
	}
	defer func() { parseFallback = orig }()

	p, err := Parse("https://ali.click/uzpqu19")
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if p == nil || p.Title != "Fallback ali.click" {
		t.Fatalf("unexpected fallback result: %+v", p)
	}
	if p.BrowserErr == nil {
		t.Fatal("expected BrowserErr on degraded fallback result")
	}
	var browserErr *BrowserParseError
	if !errors.As(p.BrowserErr, &browserErr) {
		t.Fatalf("BrowserErr is %T, want *BrowserParseError", p.BrowserErr)
	}
	if browserErr.Host != "ali.click" {
		t.Errorf("BrowserParseError.Host = %q, want ali.click", browserErr.Host)
	}
}
