package marketparse

import (
	"os"
	"testing"
)

// TestBrowserParse is an integration test for the browser-backed parser.
// It requires BROWSER_PARSER_URL to point at a running browser-parser service
// and is skipped unless BROWSER_PARSE_TEST=1 is set.
func TestBrowserParse(t *testing.T) {
	if os.Getenv("BROWSER_PARSE_TEST") != "1" {
		t.Skip("set BROWSER_PARSE_TEST=1 to run the browser parser integration test")
	}

	urls := []string{
		"https://www.wildberries.ru/catalog/1271723480/detail.aspx",
		"https://www.ozon.ru/product/turnik-brusya-press-3v1-homegyms-nastennyy-chernyy-853547425/",
	}

	for _, rawURL := range urls {
		parsed, err := Parse(rawURL)
		if err != nil {
			t.Fatalf("Parse(%s): %v", rawURL, err)
		}
		if parsed == nil {
			t.Fatalf("Parse(%s): nil result", rawURL)
		}
		t.Logf("url=%s\n  source=%s\n  title=%q\n  price=%q %q\n  image_bytes=%d",
			rawURL, parsed.Source, parsed.Title, parsed.PriceAmount, parsed.PriceCurrency, len(parsed.ImageBytes))
		if parsed.Title == "" {
			t.Errorf("Parse(%s): empty title", rawURL)
		}
		if parsed.PriceAmount == "" {
			t.Errorf("Parse(%s): empty price", rawURL)
		}
		if len(parsed.ImageBytes) == 0 {
			t.Errorf("Parse(%s): empty image", rawURL)
		}
	}
}
