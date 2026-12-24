package utils

import "testing"

func TestNormalizeLoginDevice(t *testing.T) {
	cases := []struct {
		platform string
		ua       string
		want     string
	}{
		{"ios", "", "iphone"},
		{"iPhone", "", "iphone"},
		{"android", "", "android"},
		{"pc", "", "pc"},
		{"web", "", "web"},
		{"", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)", "iphone"},
		{"", "Mozilla/5.0 (Linux; Android 14)", "android"},
		{"", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)", "web"},
	}
	for _, c := range cases {
		if got := NormalizeLoginDevice(c.platform, c.ua); got != c.want {
			t.Fatalf("platform=%q ua=%q got=%q want=%q", c.platform, c.ua, got, c.want)
		}
	}
}
