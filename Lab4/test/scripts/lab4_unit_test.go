package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestLab4UnitParseDate(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantErr bool
		wantY   int
		wantM   time.Month
		wantD   int
	}{
		{name: "valid_standard", input: "2027-03-01", wantY: 2027, wantM: time.March, wantD: 1},
		{name: "valid_leap_day", input: "2024-02-29", wantY: 2024, wantM: time.February, wantD: 29},
		{name: "valid_min_year_boundary", input: "2000-01-01", wantY: 2000, wantM: time.January, wantD: 1},
		{name: "valid_max_year_boundary", input: "2200-12-31", wantY: 2200, wantM: time.December, wantD: 31},
		{name: "invalid_non_leap_feb29", input: "2025-02-29", wantErr: true},
		{name: "invalid_feb30", input: "2027-02-30", wantErr: true},
		{name: "invalid_year_1999", input: "1999-12-31", wantErr: true},
		{name: "invalid_year_2201", input: "2201-01-01", wantErr: true},
		{name: "invalid_slash_format", input: "2027/03/01", wantErr: true},
		{name: "invalid_empty", input: "", wantErr: true},
		{name: "invalid_trailing_space", input: "2027-03-01 ", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseDate(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseDate(%q) expected error, got %v", tc.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseDate(%q) unexpected error: %v", tc.input, err)
			}
			if got.Year() != tc.wantY || got.Month() != tc.wantM || got.Day() != tc.wantD {
				t.Fatalf("parseDate(%q) = %v, want %04d-%02d-%02d", tc.input, got, tc.wantY, tc.wantM, tc.wantD)
			}
		})
	}
}

func TestLab4UnitStayDates(t *testing.T) {
	cases := []struct {
		name      string
		start     string
		end       string
		limit     int
		wantCount int
		wantFirst string
		wantLast  string
		wantErr   bool
	}{
		{name: "single_night", start: "2027-03-01", end: "2027-03-02", limit: 14, wantCount: 1, wantFirst: "2027-03-01", wantLast: "2027-03-01"},
		{name: "cross_month_feb_to_mar", start: "2027-02-27", end: "2027-03-02", limit: 14, wantCount: 3, wantFirst: "2027-02-27", wantLast: "2027-03-01"},
		{name: "cross_year_dec_to_jan", start: "2027-12-30", end: "2028-01-02", limit: 14, wantCount: 3, wantFirst: "2027-12-30", wantLast: "2028-01-01"},
		{name: "max_14_nights_boundary", start: "2027-03-01", end: "2027-03-15", limit: 14, wantCount: 14, wantFirst: "2027-03-01", wantLast: "2027-03-14"},
		{name: "over_14_nights_rejected", start: "2027-03-01", end: "2027-03-16", limit: 14, wantErr: true},
		{name: "zero_nights_same_day", start: "2027-03-01", end: "2027-03-01", limit: 14, wantErr: true},
		{name: "reversed_dates", start: "2027-03-05", end: "2027-03-01", limit: 14, wantErr: true},
		{name: "bad_start_date", start: "2027-02-30", end: "2027-03-02", limit: 14, wantErr: true},
		{name: "bad_end_date", start: "2027-03-01", end: "2027-99-01", limit: 14, wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := stayDates(tc.start, tc.end, tc.limit)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("stayDates(%q, %q, %d) expected error, got %v", tc.start, tc.end, tc.limit, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("stayDates(%q, %q, %d) unexpected error: %v", tc.start, tc.end, tc.limit, err)
			}
			if len(got) != tc.wantCount || got[0] != tc.wantFirst || got[len(got)-1] != tc.wantLast {
				t.Fatalf("stayDates(%q, %q, %d) = %v, want len=%d [%s..%s]", tc.start, tc.end, tc.limit, got, tc.wantCount, tc.wantFirst, tc.wantLast)
			}
		})
	}
}

func TestLab4UnitValidateStayAndSale(t *testing.T) {
	stayCases := []struct {
		name       string
		stay       stay
		wantNights int
		wantErr    bool
	}{
		{name: "valid_1_room_2_people", stay: stay{Room: "qt-garden", Start: "2027-03-01", End: "2027-03-03", People: 2, Rooms: 1}, wantNights: 2},
		{name: "valid_3_rooms_300_people", stay: stay{Room: "qt-garden", Start: "2027-03-01", End: "2027-03-02", People: 300, Rooms: 3}, wantNights: 1},
		{name: "empty_room", stay: stay{Room: "", Start: "2027-03-01", End: "2027-03-02", People: 1, Rooms: 1}, wantErr: true},
		{name: "zero_rooms", stay: stay{Room: "qt-garden", Start: "2027-03-01", End: "2027-03-02", People: 1, Rooms: 0}, wantErr: true},
		{name: "four_rooms_exceeds_max", stay: stay{Room: "qt-garden", Start: "2027-03-01", End: "2027-03-02", People: 4, Rooms: 4}, wantErr: true},
		{name: "people_less_than_rooms", stay: stay{Room: "qt-garden", Start: "2027-03-01", End: "2027-03-02", People: 1, Rooms: 2}, wantErr: true},
		{name: "people_exceeds_300", stay: stay{Room: "qt-garden", Start: "2027-03-01", End: "2027-03-02", People: 301, Rooms: 3}, wantErr: true},
	}

	for _, tc := range stayCases {
		t.Run("stay/"+tc.name, func(t *testing.T) {
			nights, err := validateStay(tc.stay)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("validateStay(%+v) expected error, got %v", tc.stay, nights)
				}
				return
			}
			if err != nil {
				t.Fatalf("validateStay(%+v) unexpected error: %v", tc.stay, err)
			}
			if len(nights) != tc.wantNights {
				t.Fatalf("validateStay(%+v) got %d nights, want %d", tc.stay, len(nights), tc.wantNights)
			}
		})
	}

	saleCases := []struct {
		name     string
		start    string
		now      time.Time
		wantCode string
	}{
		{name: "past_date_rejected", start: "2027-02-28", now: time.Date(2027, 3, 1, 10, 0, 0, 0, beijing), wantCode: "cutoff"},
		{name: "today_before_18_allowed", start: "2027-03-01", now: time.Date(2027, 3, 1, 17, 59, 59, 0, beijing)},
		{name: "today_at_18_cutoff_rejected", start: "2027-03-01", now: time.Date(2027, 3, 1, 18, 0, 0, 0, beijing), wantCode: "cutoff"},
		{name: "today_after_18_rejected", start: "2027-03-01", now: time.Date(2027, 3, 1, 22, 0, 0, 0, beijing), wantCode: "cutoff"},
		{name: "future_date_even_late_night_allowed", start: "2027-03-02", now: time.Date(2027, 3, 1, 23, 30, 0, 0, beijing)},
	}

	for _, tc := range saleCases {
		t.Run("sale/"+tc.name, func(t *testing.T) {
			err := validateSale(stay{Start: tc.start}, tc.now)
			if tc.wantCode == "" {
				if err != nil {
					t.Fatalf("validateSale(%q, %v) unexpected error: %v", tc.start, tc.now, err)
				}
				return
			}
			var p *problem
			if !errors.As(err, &p) || p.Code != tc.wantCode || !strings.Contains(p.Text, "预订时间") {
				t.Fatalf("validateSale(%q, %v) got %v, want problem code %q", tc.start, tc.now, err, tc.wantCode)
			}
		})
	}
}
