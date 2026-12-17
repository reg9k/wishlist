package middleware

import (
	"testing"
	"time"
)

func TestValidateAuthDate(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ttl := time.Hour

	cases := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{"fresh", "1800000000", false},
		{"within ttl", "1799999000", false},
		{"at ttl boundary", "1799996400", false},
		{"stale", "1799996399", true},
		{"very old (2020)", "1600000000", true},
		{"missing", "", true},
		{"garbage", "not-a-number", true},
		{"zero", "0", true},
		{"negative", "-1", true},
		{"slightly in future (skew)", "1800000100", false},
		{"too far in future", "1800001000", true},
	}
	for _, tc := range cases {
		err := validateAuthDate(tc.raw, now, ttl)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: validateAuthDate(%q) err = %v, wantErr %v", tc.name, tc.raw, err, tc.wantErr)
		}
	}
}
