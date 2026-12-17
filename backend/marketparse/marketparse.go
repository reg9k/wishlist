package marketparse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	xhtml "golang.org/x/net/html"
)

// Parsed is the result of parsing a marketplace product link.
type Parsed struct {
	Title         string
	Description   string
	PriceAmount   string
	PriceCurrency string
	ImageBytes    []byte
	Source        string
	// BrowserErr is non-nil when the browser parser was attempted for a
	// marketplace link, failed, and the returned Parsed is a best-effort
	// fallback. Callers should treat such a result as degraded.
	BrowserErr error
}

// BrowserParseError describes a failure of the browser-backed parser that led
// to a degraded, best-effort result. It is exposed through Parsed.BrowserErr.
type BrowserParseError struct {
	Host string
	Err  error
}

func (e *BrowserParseError) Error() string {
	return fmt.Sprintf("browser parser failed for %s: %v", e.Host, e.Err)
}

func (e *BrowserParseError) Unwrap() error { return e.Err }

// ErrInvalidURL is returned when the supplied string is not an absolute http(s) URL.
var ErrInvalidURL = errors.New("invalid url")

const (
	userAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	maxImageBytes  = 5 << 20 // 5 MiB
	maxHTMLBytes   = 4 << 20 // 4 MiB
	requestTimeout = 10 * time.Second
)

// All outbound requests from the parser use SSRF-safe clients: every resolved
// IP is checked at dial time and every redirect hop is validated (see ssrf.go).
var imageClient = newSafeHTTPClient(25 * time.Second)

var httpClient = newSafeHTTPClient(requestTimeout)

var (
	wbCatalogRe = regexp.MustCompile(`/catalog/(\d+)`)

	ozonProductPathRe = regexp.MustCompile(`(?i)^/product/(.+?)/?$`)

	ymPriceObjectRe = regexp.MustCompile(`"price"\s*:\s*\{\s*"value"\s*:\s*"?([0-9][0-9.,\s]*)`)

	ozonCardPriceStrRe = regexp.MustCompile(`"cardPrice"\s*:\s*"([^"]+)"`)
	ozonPriceStrRe     = regexp.MustCompile(`"price"\s*:\s*"([^"]+)"`)
	ozonCardPriceNumRe = regexp.MustCompile(`"cardPrice"\s*:\s*([0-9]+)`)
	ozonPriceNumRe     = regexp.MustCompile(`"price"\s*:\s*([0-9]+)`)

	ozonAPITitleEscRe   = regexp.MustCompile(`\\"title\\"\s*:\s*\\"([^"\\]+)`)
	ozonAPITitlePlainRe = regexp.MustCompile(`"title"\s*:\s*"([^"]+)"`)
)

// parseFallback extracts product data without the browser parser. It is a
// variable so unit tests can stub the network-dependent fallback parsers.
var parseFallback = func(host string, u *url.URL) *Parsed {
	switch {
	case isWildberriesHost(host):
		return parseWildberries(u)
	case isOzonHost(host):
		return parseOzon(u)
	case isYandexMarketHost(host):
		return parseYandexMarket(u)
	default:
		return parseGeneric(u)
	}
}

// Parse detects the marketplace by host and extracts product information.
// It is deliberately forgiving: if a marketplace page/API is unavailable it
// still returns a best-effort result instead of an error (the only error is an
// invalid URL). If the browser parser was attempted and failed, the fallback
// result carries a non-nil BrowserErr so callers can tell it is degraded.
func Parse(rawURL string) (*Parsed, error) {
	return ParseContext(context.Background(), rawURL)
}

// ParseContext is Parse with request-context propagation to the browser
// parser relay. Cancellation/deadline of ctx aborts the relay call.
func ParseContext(ctx context.Context, rawURL string) (*Parsed, error) {
	started := time.Now()
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, ErrInvalidURL
	}

	host := strings.ToLower(u.Hostname())
	host = strings.TrimPrefix(host, "www.")

	// The endpoint fetches user-supplied URLs, so do not allow it to reach
	// loopback/link-local/private network addresses (basic SSRF protection).
	if isPrivateHost(host) {
		return nil, ErrInvalidURL
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	marketplace := isWildberriesHost(host) || isOzonHost(host) || isYandexMarketHost(host) || isAliExpressHost(host)
	var browserErr error
	if marketplace {
		p, err := ParseViaBrowserContext(ctx, rawURL)
		if err == nil && p != nil {
			return p, nil
		}
		if err == nil {
			err = errors.New("browser parser returned an empty result")
		}
		// Never swallow parser failures: log host and duration (no query/PII)
		// and keep the error on the fallback result so callers can notify users.
		log.Printf("marketparse: browser parser failed host=%s duration_ms=%d err=%v",
			host, time.Since(started).Milliseconds(), err)
		browserErr = &BrowserParseError{Host: host, Err: err}
	}

	p := parseFallback(host, u)
	if p != nil && browserErr != nil {
		p.BrowserErr = browserErr
	}
	return p, nil
}

func isWildberriesHost(host string) bool {
	return host == "wildberries.ru" || host == "wb.ru" ||
		strings.HasSuffix(host, ".wildberries.ru") || strings.HasSuffix(host, ".wb.ru")
}

func isOzonHost(host string) bool {
	return host == "ozon.ru" || strings.HasSuffix(host, ".ozon.ru")
}

func isYandexMarketHost(host string) bool {
	return host == "market.yandex.ru" || host == "market.yandex.com" ||
		strings.HasSuffix(host, ".market.yandex.ru")
}

func isAliExpressHost(host string) bool {
	return host == "aliexpress.ru" || host == "aliexpress.com" || host == "aliexpress.us" ||
		strings.HasSuffix(host, ".aliexpress.ru") || strings.HasSuffix(host, ".aliexpress.com") ||
		// Short product links shared from the AliExpress app use ali.click.
		host == "ali.click" || strings.HasSuffix(host, ".ali.click")
}

// ---------------------------------------------------------------------------
// Wildberries
// ---------------------------------------------------------------------------

type wbProduct struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Brand       string `json:"brand"`
	Description string `json:"description"`
	SalePriceU  int64  `json:"salePriceU"`
	Sizes       []struct {
		Price struct {
			Basic   int64 `json:"basic"`
			Product int64 `json:"product"`
		} `json:"price"`
	} `json:"sizes"`
}

type wbCardResponse struct {
	Data struct {
		Products []wbProduct `json:"products"`
	} `json:"data"`
	Products []wbProduct `json:"products"`
}

func parseWildberries(u *url.URL) *Parsed {
	p := &Parsed{Source: "wildberries"}

	nm := ""
	if m := wbCatalogRe.FindStringSubmatch(u.Path); len(m) > 1 {
		nm = m[1]
	}
	if nm == "" {
		nm = u.Query().Get("nm")
	}

	var nmID int64
	if nm != "" {
		nmID, _ = strconv.ParseInt(nm, 10, 64)
	}

	if nmID > 0 {
		for _, apiURL := range []string{
			fmt.Sprintf("https://card.wb.ru/cards/v2/detail?appType=1&curr=rub&dest=-1257786&spp=30&nm=%d", nmID),
			fmt.Sprintf("https://card.wb.ru/cards/v1/detail?appType=1&curr=rub&dest=-1257786&spp=30&nm=%d", nmID),
		} {
			body, _, err := fetch(apiURL, "application/json")
			if err != nil {
				continue
			}
			if applyWBCard(body, p) {
				break
			}
		}
		// The price API is often geo-blocked; card.json on the image CDN still
		// provides the real product name, brand and description.
		if p.Title == "" || p.Description == "" {
			applyWBCardInfo(nmID, p)
		}
	}

	// Page-based fallback (og tags), works only when WB does not block the IP.
	if p.Title == "" || p.ImageBytes == nil {
		if body, _, err := fetch(u.String(), "text/html"); err == nil {
			info := parseDoc(body)
			fillFromDoc(p, info, u)
		}
	}

	if nmID > 0 {
		if p.ImageBytes == nil {
			p.ImageBytes = fetchWBImage(nmID)
		}
		if p.Title == "" {
			p.Title = fmt.Sprintf("Wildberries %d", nmID)
		}
	}
	if p.Title == "" {
		p.Title = "Wildberries"
	}
	return p
}

func applyWBCard(body []byte, p *Parsed) bool {
	var resp wbCardResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return false
	}
	products := resp.Data.Products
	if len(products) == 0 {
		products = resp.Products
	}
	if len(products) == 0 {
		return false
	}
	product := products[0]

	title := strings.TrimSpace(product.Name)
	if brand := strings.TrimSpace(product.Brand); brand != "" && title != "" {
		title = brand + " / " + title
	}
	if title == "" {
		title = strings.TrimSpace(product.Brand)
	}
	if title != "" {
		p.Title = title
	}
	if product.Description != "" {
		p.Description = product.Description
	}

	var priceKopecks int64
	if len(product.Sizes) > 0 && product.Sizes[0].Price.Product > 0 {
		priceKopecks = product.Sizes[0].Price.Product
	} else if product.SalePriceU > 0 {
		priceKopecks = product.SalePriceU
	}
	if priceKopecks > 0 {
		p.PriceAmount = formatKopecks(priceKopecks)
		p.PriceCurrency = "RUB"
	}
	return true
}

type wbCardInfo struct {
	IMTName     string `json:"imt_name"`
	Description string `json:"description"`
	Selling     struct {
		BrandName string `json:"brand_name"`
	} `json:"selling"`
}

// applyWBCardInfo loads the product card JSON hosted on the same basket CDN as
// the images. It is available even when card.wb.ru is blocked for the client IP.
func applyWBCardInfo(nm int64, p *Parsed) bool {
	vol := nm / 100000
	part := nm / 1000
	for _, host := range wbBasketHosts(nm) {
		cardURL := fmt.Sprintf("https://%s.wbbasket.ru/vol%d/part%d/%d/info/ru/card.json", host, vol, part, nm)
		body, _, err := fetch(cardURL, "application/json")
		if err != nil {
			continue
		}
		var info wbCardInfo
		if err := json.Unmarshal(body, &info); err != nil {
			continue
		}
		title := strings.TrimSpace(info.IMTName)
		if brand := strings.TrimSpace(info.Selling.BrandName); brand != "" && title != "" {
			title = brand + " / " + title
		}
		if title != "" {
			p.Title = title
		}
		if info.Description != "" {
			p.Description = info.Description
		}
		return title != ""
	}
	return false
}

// wbBasketHosts returns candidate basket hosts for a product id.
func wbBasketHosts(nm int64) []string {
	vol := nm / 100000
	host := wbBasketHost(vol)
	hosts := []string{host}
	if vol > 6125 {
		if n, err := strconv.Atoi(strings.TrimPrefix(host, "basket-")); err == nil && n < 99 {
			hosts = append(hosts, fmt.Sprintf("basket-%02d", n+1))
		}
	}
	return hosts
}

// wbBasketHost returns the basket host for a given vol (nm/100000).
// The table mirrors the well-known WB basket ranges; beyond the table the
// number is extrapolated (each next basket covers 144 vol).
func wbBasketHost(vol int64) string {
	type step struct {
		max  int64
		host string
	}
	table := []step{
		{143, "basket-01"},
		{287, "basket-02"},
		{431, "basket-03"},
		{719, "basket-04"},
		{1007, "basket-05"},
		{1061, "basket-06"},
		{1115, "basket-07"},
		{1169, "basket-08"},
		{1313, "basket-09"},
		{1601, "basket-10"},
		{1655, "basket-11"},
		{1919, "basket-12"},
		{2045, "basket-13"},
		{2189, "basket-14"},
		{2405, "basket-15"},
		{2621, "basket-16"},
		{2837, "basket-17"},
		{3053, "basket-18"},
		{3269, "basket-19"},
		{3485, "basket-20"},
		{3701, "basket-21"},
		{3917, "basket-22"},
		{4133, "basket-23"},
		{4349, "basket-24"},
		{4565, "basket-25"},
		{4877, "basket-26"},
		{5189, "basket-27"},
		{5501, "basket-28"},
		{5813, "basket-29"},
		{6125, "basket-30"},
	}
	for _, s := range table {
		if vol <= s.max {
			return s.host
		}
	}
	n := int64(30) + (vol-6125+143)/144
	if n > 99 {
		n = 99
	}
	return fmt.Sprintf("basket-%02d", n)
}

func fetchWBImage(nm int64) []byte {
	vol := nm / 100000
	part := nm / 1000
	for _, h := range wbBasketHosts(nm) {
		for _, size := range []string{"c516x688", "big", "c246x328"} {
			imgURL := fmt.Sprintf("https://%s.wbbasket.ru/vol%d/part%d/%d/images/%s/1.webp", h, vol, part, nm, size)
			if data := fetchImage(imgURL, "https://www.wildberries.ru/"); len(data) > 0 {
				return data
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Ozon
// ---------------------------------------------------------------------------

func parseOzon(u *url.URL) *Parsed {
	p := &Parsed{Source: "ozon"}

	id, slug := ozonIDSku(u.Path)

	// Composer API first (sometimes available even when the site is protected).
	if id != "" {
		apiURL := "https://api.ozon.ru/composer-api.bx/page/json/v2?url=/product/" + id + "/"
		if body, _, err := fetch(apiURL, "application/json"); err == nil {
			if p.Title == "" {
				for _, re := range []*regexp.Regexp{ozonAPITitleEscRe, ozonAPITitlePlainRe} {
					if m := re.FindSubmatch(body); len(m) > 1 {
						candidate := cleanJSONString(string(m[1]))
						if candidate != "" && !isGenericOzonTitle(candidate) {
							p.Title = candidate
							break
						}
					}
				}
			}
			if p.PriceAmount == "" {
				p.PriceAmount = ozonPriceFromJSON(body)
				if p.PriceAmount != "" {
					p.PriceCurrency = "RUB"
				}
			}
		}
	}

	// HTML fallback.
	if body, _, err := fetch(u.String(), "text/html"); err == nil {
		info := parseDoc(body)
		fillFromDoc(p, info, u)
		if p.PriceAmount == "" {
			if amount := ozonPriceFromJSON(body); amount != "" {
				p.PriceAmount = amount
				p.PriceCurrency = "RUB"
			}
		}
		if p.Title == "" || isGenericOzonTitle(p.Title) {
			p.Title = strings.TrimSpace(info.Title)
		}
	}

	if isGenericOzonTitle(p.Title) {
		p.Title = ""
	}

	if p.Title == "" && slug != "" {
		p.Title = titleizeSlug(slug)
	}
	if p.Title == "" {
		if id != "" {
			p.Title = "Ozon " + id
		} else {
			p.Title = "Ozon"
		}
	}
	return p
}

// ozonIDSku extracts the numeric product id and the slug from an Ozon path.
func ozonIDSku(path string) (id, slug string) {
	m := ozonProductPathRe.FindStringSubmatch(path)
	if len(m) < 2 {
		return "", ""
	}
	segment := strings.Trim(m[1], "/")
	parts := strings.Split(segment, "-")
	if len(parts) > 1 {
		last := parts[len(parts)-1]
		if isDigits(last) && len(last) >= 5 {
			return last, strings.Join(parts[:len(parts)-1], "-")
		}
	}
	if isDigits(segment) && len(segment) >= 5 {
		return segment, ""
	}
	return "", segment
}

func isGenericOzonTitle(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	return l == "" || l == "ozon" || l == "ozon.ru" || strings.HasPrefix(l, "купить")
}

func ozonPriceFromJSON(body []byte) string {
	for _, re := range []*regexp.Regexp{ozonCardPriceStrRe, ozonPriceStrRe} {
		if m := re.FindSubmatch(body); len(m) > 1 {
			if amount := normalizeAmount(string(m[1])); amount != "" {
				return amount
			}
		}
	}
	for _, re := range []*regexp.Regexp{ozonCardPriceNumRe, ozonPriceNumRe} {
		if m := re.FindSubmatch(body); len(m) > 1 {
			if amount := normalizeAmount(string(m[1])); amount != "" {
				return amount
			}
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Yandex Market
// ---------------------------------------------------------------------------

func parseYandexMarket(u *url.URL) *Parsed {
	p := &Parsed{Source: "yandex_market"}

	if body, _, err := fetch(u.String(), "text/html"); err == nil {
		if !isCaptchaPage(body) {
			info := parseDoc(body)
			fillFromDoc(p, info, u)
			if p.PriceAmount == "" {
				if m := ymPriceObjectRe.FindSubmatch(body); len(m) > 1 {
					if amount := normalizeAmount(string(m[1])); amount != "" {
						p.PriceAmount = amount
						p.PriceCurrency = "RUB"
					}
				}
			}
		}
	}

	if p.Title == "" {
		if slug := slugFromMarketPath(u.Path); slug != "" {
			p.Title = titleizeSlug(slug)
		}
	}
	if p.Title == "" {
		p.Title = "Yandex Market"
	}
	if p.PriceAmount != "" && p.PriceCurrency == "" {
		p.PriceCurrency = "RUB"
	}
	return p
}

// isCaptchaPage reports whether the response is an anti-bot challenge. Such
// pages often carry a generic og:title ("Яндекс", "Ozon") and a captcha logo
// in og:image, which must not be used as product data.
func isCaptchaPage(body []byte) bool {
	lower := bytes.ToLower(body)
	return bytes.Contains(lower, []byte("showcaptcha")) ||
		bytes.Contains(lower, []byte("вы не робот")) ||
		bytes.Contains(lower, []byte("smartcaptcha"))
}

func slugFromMarketPath(path string) string {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	for i := len(segments) - 1; i > 0; i-- {
		if !isDigits(segments[i]) {
			continue
		}
		candidate := segments[i-1]
		candidate = strings.TrimPrefix(candidate, "product--")
		candidate = strings.TrimPrefix(candidate, "product-")
		candidate = strings.TrimPrefix(candidate, "card-")
		if candidate == "" || candidate == "card" || candidate == "product" || isDigits(candidate) {
			continue
		}
		return candidate
	}
	return ""
}

// ---------------------------------------------------------------------------
// Generic page
// ---------------------------------------------------------------------------

func parseGeneric(u *url.URL) *Parsed {
	p := &Parsed{Source: "generic"}
	if body, _, err := fetch(u.String(), "text/html"); err == nil {
		info := parseDoc(body)
		fillFromDoc(p, info, u)
	}
	if p.Title == "" {
		if slug := slugFromMarketPath(u.Path); slug != "" {
			p.Title = titleizeSlug(slug)
		}
	}
	if p.Title == "" {
		p.Title = u.Hostname()
	}
	return p
}

// ---------------------------------------------------------------------------
// HTML helpers
// ---------------------------------------------------------------------------

type docInfo struct {
	Title         string
	Description   string
	ImageURL      string
	PriceAmount   string
	PriceCurrency string
}

func parseDoc(body []byte) *docInfo {
	info := &docInfo{}
	meta := map[string]string{}
	var jsonLD []string

	tokenizer := xhtml.NewTokenizer(bytes.NewReader(body))
	var inTitle, inJSONLD bool
	var titleBuf, jsonBuf strings.Builder

	for {
		tt := tokenizer.Next()
		if tt == xhtml.ErrorToken {
			break
		}
		switch tt {
		case xhtml.TextToken:
			if inTitle {
				titleBuf.Write(tokenizer.Text())
			}
			if inJSONLD {
				jsonBuf.Write(tokenizer.Text())
			}
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			token := tokenizer.Token()
			switch strings.ToLower(token.Data) {
			case "meta":
				key := ""
				for _, attr := range token.Attr {
					switch strings.ToLower(attr.Key) {
					case "property", "name":
						if key == "" {
							key = strings.ToLower(attr.Val)
						}
					}
				}
				content := attrValue(token.Attr, "content")
				if strings.HasPrefix(key, "og:") && content != "" {
					if _, exists := meta[key]; !exists {
						meta[key] = stdhtml.UnescapeString(content)
					}
				}
			case "title":
				inTitle = true
				titleBuf.Reset()
			case "script":
				if strings.Contains(strings.ToLower(attrValue(token.Attr, "type")), "ld+json") {
					inJSONLD = true
					jsonBuf.Reset()
				}
			}
		case xhtml.EndTagToken:
			token := tokenizer.Token()
			switch strings.ToLower(token.Data) {
			case "title":
				inTitle = false
				if meta["og:title"] == "" {
					meta["title"] = stdhtml.UnescapeString(strings.TrimSpace(titleBuf.String()))
				}
			case "script":
				if inJSONLD {
					jsonLD = append(jsonLD, jsonBuf.String())
					inJSONLD = false
				}
			}
		}
	}

	info.Title = strings.TrimSpace(meta["og:title"])
	if info.Title == "" {
		info.Title = strings.TrimSpace(meta["title"])
	}
	info.Description = strings.TrimSpace(meta["og:description"])
	info.ImageURL = strings.TrimSpace(meta["og:image"])

	for _, raw := range jsonLD {
		applyJSONLD([]byte(raw), info)
	}
	return info
}

func attrValue(attrs []xhtml.Attribute, key string) string {
	for _, attr := range attrs {
		if strings.EqualFold(attr.Key, key) {
			return attr.Val
		}
	}
	return ""
}

func applyJSONLD(raw []byte, info *docInfo) {
	var v interface{}
	if err := json.Unmarshal(raw, &v); err != nil {
		return
	}
	walkJSONLD(v, info)
}

func walkJSONLD(v interface{}, info *docInfo) {
	switch node := v.(type) {
	case []interface{}:
		for _, item := range node {
			walkJSONLD(item, info)
		}
	case map[string]interface{}:
		typ, _ := node["@type"].(string)
		if strings.EqualFold(typ, "Product") {
			if info.Title == "" {
				if name, ok := node["name"].(string); ok {
					info.Title = strings.TrimSpace(name)
				}
			}
			if info.Description == "" {
				if desc, ok := node["description"].(string); ok {
					info.Description = strings.TrimSpace(desc)
				}
			}
			if info.ImageURL == "" {
				if img := firstImageURL(node["image"]); img != "" {
					info.ImageURL = img
				}
			}
			if info.PriceAmount == "" {
				applyOffer(node["offers"], info)
			}
		}
		for _, child := range node {
			walkJSONLD(child, info)
		}
	}
}

func applyOffer(v interface{}, info *docInfo) {
	switch offers := v.(type) {
	case map[string]interface{}:
		if price, ok := offers["price"]; ok {
			info.PriceAmount = valueToAmount(price)
		}
		if currency, ok := offers["priceCurrency"].(string); ok {
			info.PriceCurrency = strings.ToUpper(strings.TrimSpace(currency))
		}
	case []interface{}:
		for _, offer := range offers {
			applyOffer(offer, info)
			if info.PriceAmount != "" {
				return
			}
		}
	}
}

func firstImageURL(v interface{}) string {
	switch img := v.(type) {
	case string:
		return strings.TrimSpace(img)
	case []interface{}:
		for _, item := range img {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	case map[string]interface{}:
		if s, ok := img["url"].(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func fillFromDoc(p *Parsed, info *docInfo, base *url.URL) {
	if info == nil {
		return
	}
	if p.Title == "" && info.Title != "" {
		p.Title = info.Title
	}
	if p.Description == "" && info.Description != "" {
		p.Description = info.Description
	}
	if p.PriceAmount == "" && info.PriceAmount != "" {
		p.PriceAmount = info.PriceAmount
		p.PriceCurrency = info.PriceCurrency
	}
	if p.ImageBytes == nil && info.ImageURL != "" {
		imgURL := info.ImageURL
		if parsed, err := base.Parse(imgURL); err == nil {
			imgURL = parsed.String()
		}
		p.ImageBytes = fetchImage(imgURL, base.String())
	}
}

// ---------------------------------------------------------------------------
// HTTP helpers
// ---------------------------------------------------------------------------

func fetch(rawURL, accept string) ([]byte, string, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	if err := validateOutboundURL(req.URL); err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}

	resp, err := imageClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, "", fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHTMLBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(body) > maxHTMLBytes {
		body = body[:maxHTMLBytes]
	}
	return body, resp.Header.Get("Content-Type"), nil
}

func fetchImage(rawURL, referer string) []byte {
	if rawURL == "" {
		return nil
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil
	}
	if err := validateOutboundURL(req.URL); err != nil {
		return nil
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxImageBytes {
		return nil
	}
	return data
}

// ---------------------------------------------------------------------------
// Amount helpers
// ---------------------------------------------------------------------------

func formatKopecks(kopecks int64) string {
	if kopecks < 0 {
		kopecks = 0
	}
	return fmt.Sprintf("%d.%02d", kopecks/100, kopecks%100)
}

func normalizeAmount(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\u00a0", "")
	s = strings.ReplaceAll(s, "\u202f", "")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "₽", "")
	s = strings.ReplaceAll(s, "руб.", "")
	s = strings.ReplaceAll(s, "руб", "")
	s = strings.ReplaceAll(s, "RUB", "")
	s = strings.ReplaceAll(s, "rub", "")
	s = strings.TrimSpace(s)

	if s == "" {
		return ""
	}

	hasDot := strings.Contains(s, ".")
	hasComma := strings.Contains(s, ",")
	switch {
	case hasDot && hasComma:
		// Assume dot is a thousands separator and comma is decimal.
		s = strings.ReplaceAll(s, ".", "")
		s = strings.ReplaceAll(s, ",", ".")
	case hasComma:
		s = strings.ReplaceAll(s, ",", ".")
	}

	// Strip any remaining non-numeric characters except a single dot.
	var b strings.Builder
	for _, r := range s {
		if (r >= '0' && r <= '9') || r == '.' {
			b.WriteRune(r)
		}
	}
	s = b.String()
	if strings.Count(s, ".") > 1 {
		// Keep the last dot as a decimal separator.
		last := strings.LastIndex(s, ".")
		s = strings.ReplaceAll(s[:last], ".", "") + s[last:]
	}
	if s == "" {
		return ""
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return ""
	}
	if f <= 0 {
		return ""
	}
	// Heuristic for raw integer kopecks (Ozon/other JSON APIs).
	if !hasDot && !hasComma {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n >= 100000 && n%100 == 0 {
			f = float64(n) / 100
		}
	}
	return fmt.Sprintf("%.2f", f)
}

func valueToAmount(v interface{}) string {
	switch value := v.(type) {
	case string:
		return normalizeAmount(value)
	case float64:
		if value <= 0 {
			return ""
		}
		if value >= 100000 && math.Mod(value, 100) == 0 {
			value = value / 100
		}
		return fmt.Sprintf("%.2f", value)
	case json.Number:
		return normalizeAmount(value.String())
	}
	return ""
}

// ---------------------------------------------------------------------------
// Misc helpers
// ---------------------------------------------------------------------------

func cleanJSONString(s string) string {
	s = strings.TrimSpace(s)
	if unescaped, err := strconv.Unquote(`"` + s + `"`); err == nil {
		s = unescaped
	}
	return stdhtml.UnescapeString(strings.TrimSpace(s))
}

func titleizeSlug(slug string) string {
	s := strings.ReplaceAll(slug, "-", " ")
	s = strings.ReplaceAll(s, "_", " ")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
