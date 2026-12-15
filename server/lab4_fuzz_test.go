package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

func FuzzStayDates(f *testing.F) {
	f.Add("2027-03-01", "2027-03-03")
	f.Add("2027-02-28", "2027-03-02")
	f.Add("2027-12-30", "2028-01-02")
	f.Add("2027-03-01", "2027-03-01")
	f.Add("2027-02-30", "2027-03-02")
	f.Add("1999-12-31", "2000-01-02")
	f.Add("", "")

	f.Fuzz(func(t *testing.T, start, end string) {
		dates, err := stayDates(start, end, 14)
		if err != nil {
			return
		}
		if len(dates) < 1 || len(dates) > 14 {
			t.Fatalf("stayDates(%q, %q) returned out-of-range length %d", start, end, len(dates))
		}
		prev, err := parseDate(dates[0])
		if err != nil {
			t.Fatalf("first returned date %q is invalid: %v", dates[0], err)
		}
		for i := 1; i < len(dates); i++ {
			cur, err := parseDate(dates[i])
			if err != nil {
				t.Fatalf("returned date %q is invalid: %v", dates[i], err)
			}
			if !cur.Equal(prev.AddDate(0, 0, 1)) {
				t.Fatalf("non-consecutive dates: %v -> %v", prev, cur)
			}
			prev = cur
		}
		_ = validateSale(stay{Start: start}, time.Date(2027, 3, 1, 18, 0, 0, 0, beijing))
	})
}

func FuzzCleanText(f *testing.F) {
	f.Add("正常酒店名称", 64)
	f.Add("  带前后空格  ", 20)
	f.Add("包含\n换行", 20)
	f.Add("包含\x00空字节", 20)
	f.Add(strings.Repeat("字", 100), 10)

	f.Fuzz(func(t *testing.T, raw string, limit int) {
		if limit < 0 {
			limit = 0
		}
		if limit > 4096 {
			limit = 4096
		}
		got := cleanText(raw, limit)
		if got == "" {
			return
		}
		if utf8.RuneCountInString(got) > limit {
			t.Fatalf("cleanText exceeded limit %d: got %d runes", limit, utf8.RuneCountInString(got))
		}
		if strings.ContainsFunc(got, unicode.IsControl) {
			t.Fatalf("cleanText returned control rune in %q", got)
		}
	})
}

func FuzzCleanMultilineText(f *testing.F) {
	f.Add("第一行\r\n第二行\t附注", 200)
	f.Add("非法\x00控制符", 200)
	f.Add("", 10)

	f.Fuzz(func(t *testing.T, raw string, limit int) {
		if limit < 0 {
			limit = 0
		}
		if limit > 4096 {
			limit = 4096
		}
		got := cleanMultilineText(raw, limit)
		if got == "" {
			return
		}
		if utf8.RuneCountInString(got) > limit {
			t.Fatalf("cleanMultilineText exceeded limit %d", limit)
		}
		if strings.ContainsFunc(got, func(r rune) bool {
			return unicode.IsControl(r) && r != '\n' && r != '\t'
		}) {
			t.Fatalf("cleanMultilineText retained forbidden control rune in %q", got)
		}
	})
}

func FuzzDecode(f *testing.F) {
	f.Add(`{"action":"book","hotel":"qt"}`)
	f.Add(`{"unknown":123}`)
	f.Add(`{}{}`)
	f.Add(`not-json`)
	f.Add(``)

	f.Fuzz(func(t *testing.T, payload string) {
		req := httptest.NewRequest(http.MethodPost, "/api/commands", strings.NewReader(payload))
		rec := httptest.NewRecorder()
		var cmd command
		_ = decode(rec, req, &cmd)
	})
}

func FuzzAuthToken(f *testing.F) {
	f.Add("")
	f.Add("Bearer abcdef0123456789")
	f.Add("bearer token-value")
	f.Add("Basic dXNlcjpwYXNz")

	f.Fuzz(func(t *testing.T, header string) {
		req := httptest.NewRequest(http.MethodGet, "/api/state", nil)
		req.Header.Set("Authorization", header)
		_ = authToken(req)
	})
}
