package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLab4SendNonProblemError(t *testing.T) {
	rec := httptest.NewRecorder()
	send(rec, nil, errors.New("driver failure"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d", rec.Code)
	}
	var body problem
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to decode error body: %v", err)
	}
	if body.Code != "server" {
		t.Fatalf("expected code %q, got %q", "server", body.Code)
	}
}

func TestLab4AuthSlotReleasedOnBadJSON(t *testing.T) {
	s := &service{}
	h := s.routes("", nil)

	for i := range 10 {
		done := make(chan int, 1)
		go func() {
			req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader("not-json"))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			done <- rec.Code
		}()

		select {
		case code := <-done:
			if code != http.StatusBadRequest {
				t.Fatalf("attempt %d: expected status 400, got %d", i, code)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("attempt %d: /api/login blocked after malformed JSON (authSlots semaphore leak/deadlock)", i)
		}
	}
}

func TestLab4SafeNoteRedactsGroupedPhone(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		forbidden []string
		mustKeep  []string
	}{
		{
			name:      "space_grouped_mobile",
			input:     "请拨打 138 1234 5678 联系",
			forbidden: []string{"138 1234 5678", "1234", "5678"},
			mustKeep:  []string{"〔号码已隐藏〕"},
		},
		{
			name:      "hyphen_and_country_code",
			input:     "电话 +86-139-8765-4321 或 025-8888-9999",
			forbidden: []string{"139", "8765", "4321", "8888", "9999"},
			mustKeep:  []string{"〔号码已隐藏〕"},
		},
		{
			name:      "preserve_iso_date",
			input:     "因 2027-03-02 临时停水取消",
			forbidden: []string{"〔号码已隐藏〕"},
			mustKeep:  []string{"2027-03-02"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := safeNote(tc.input)
			for _, badStr := range tc.forbidden {
				if strings.Contains(got, badStr) {
					t.Fatalf("safeNote(%q) = %q, must not contain %q", tc.input, got, badStr)
				}
			}
			for _, want := range tc.mustKeep {
				if !strings.Contains(got, want) {
					t.Fatalf("safeNote(%q) = %q, must contain %q", tc.input, got, want)
				}
			}
		})
	}
}

func TestLab4BaselineRealFixesWithDB(t *testing.T) {
	s, setClock := postgresTestService(t)
	ctx := context.Background()
	handler := s.routes(t.TempDir(), nil)

	login := func(path, username, password string) string {
		t.Helper()
		return expectAPI[signInResult](t, callAPI(handler, http.MethodPost, path, "", credentials{
			Username: username, Password: password,
		}), http.StatusOK).Token
	}

	adminToken := login("/api/login", "admin", "isolated-test-admin")
	custToken := login("/api/register", "lab4-fix-guest", "lab4-fix-guest-pass")
	expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", adminToken, command{
		Action: "staff_create",
		User:   credentials{Username: "lab4-fix-staff", Password: "lab4-fix-staff-pass", Hotel: "qt"},
	}), http.StatusOK)
	staffToken := login("/api/login", "lab4-fix-staff", "lab4-fix-staff-pass")

	stayRange := stay{Room: "qt-garden", Start: "2027-03-02", End: "2027-03-04", People: 2, Rooms: 1}
	quoted, err := s.quote(ctx, "", "qt", "", stayRange)
	if err != nil {
		t.Fatalf("quote: %v", err)
	}

	t.Run("issue6_unverified_booking_audit_object", func(t *testing.T) {
		badBook := command{
			Action: "book",
			Key:    "lab4-spoof-book-id-01",
			Hotel:  "qt",
			ID:     "spoofed-order-id",
			Booking: booking{
				stay:   stayRange,
				Name:   "审计测试",
				Phone:  "13812345678",
				Nights: []night{{Date: "2027-03-02", Price: 1}, {Date: "2027-03-03", Price: 1}},
			},
		}
		rec := callAPI(handler, http.MethodPost, "/api/commands", custToken, badBook)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 when book supplies top-level id, got %d (%s)", rec.Code, rec.Body.String())
		}
		view := expectAPI[snapshot](t, callAPI(handler, http.MethodGet, "/api/state", staffToken, nil), http.StatusOK)
		for _, entry := range view.Audit {
			if entry.Object == "spoofed-order-id" {
				t.Fatalf("unverified client id leaked into audit log: %+v", entry)
			}
		}
	})

	t.Run("issue8_truncated_png_rejected", func(t *testing.T) {
		truncatedPNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
		rec := uploadMultipartPhoto(handler, staffToken, "qt", "截断图", "trunc.png", truncatedPNG)
		expectAPI[problem](t, rec, http.StatusBadRequest)
	})

	t.Run("issue7_preview_incident_post_lock_clock", func(t *testing.T) {
		placed := expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", custToken, command{
			Action: "book",
			Key:    "lab4-preview-lock-01",
			Hotel:  "qt",
			Booking: booking{
				stay:   stayRange,
				Name:   "时钟测试",
				Phone:  "13812345678",
				Nights: quoted.Nights,
			},
		}), http.StatusOK)
		deadline := time.UnixMilli(placed.Order.Deadline)

		// 在截止时刻前 1 秒锁住酒店行，使 previewIncident 阻塞在 lockHotel。
		setClock(deadline.Add(-1 * time.Second))
		lockerTx, err := s.pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin locker tx: %v", err)
		}
		defer func() { _ = lockerTx.Rollback(ctx) }()
		if err := lockHotel(ctx, lockerTx, "qt"); err != nil {
			t.Fatalf("lockHotel: %v", err)
		}

		filters := url.Values{
			"hotel": {"qt"},
			"room":  {"qt-garden"},
			"start": {stayRange.Start},
			"end":   {stayRange.End},
		}
		type previewRes struct {
			count int
			err   error
		}
		ch := make(chan previewRes, 1)
		go func() {
			out, pErr := s.previewIncident(ctx, staffToken, filters)
			ch <- previewRes{count: out.Count, err: pErr}
		}()

		// 等待 previewIncident 进入锁等待后，将时钟推进到截止时刻并释放锁。
		time.Sleep(150 * time.Millisecond)
		setClock(deadline)
		if err := lockerTx.Commit(ctx); err != nil {
			t.Fatalf("commit locker tx: %v", err)
		}

		waited := <-ch
		if waited.err != nil {
			t.Fatalf("waited previewIncident: %v", waited.err)
		}
		immediate, err := s.previewIncident(ctx, staffToken, filters)
		if err != nil {
			t.Fatalf("immediate previewIncident: %v", err)
		}
		if waited.count != 0 || immediate.Count != 0 {
			t.Fatalf("preview at deadline mismatch: waited=%d immediate=%d, want 0 and 0", waited.count, immediate.Count)
		}
	})

	t.Run("issue5_grouped_phone_not_retained_in_history", func(t *testing.T) {
		stayLater := stay{Room: "qt-garden", Start: "2027-03-06", End: "2027-03-07", People: 1, Rooms: 1}
		offerLater, err := s.quote(ctx, "", "qt", "", stayLater)
		if err != nil {
			t.Fatalf("quote later: %v", err)
		}
		placed := expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", custToken, command{
			Action: "book",
			Key:    "lab4-phone-history-01",
			Hotel:  "qt",
			Booking: booking{
				stay:   stayLater,
				Name:   "脱敏测试",
				Phone:  "13812345678",
				Nights: offerLater.Nights,
			},
		}), http.StatusOK)

		expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", custToken, command{
			Action: "cancel",
			ID:     placed.ID,
			Key:    "lab4-phone-cancel-01",
			Note:   "行程取消，回拨请打 138 1234 5678",
		}), http.StatusOK)

		// 推进 8 天并执行清理维护，核对工作人员快照不再暴露任何分组手机号。
		setClock(time.UnixMilli(placed.Order.Created).Add(8 * 24 * time.Hour))
		if err := s.maintain(ctx); err != nil {
			t.Fatalf("maintain: %v", err)
		}
		staffToken = login("/api/login", "lab4-fix-staff", "lab4-fix-staff-pass")
		rec := callAPI(handler, http.MethodGet, "/api/state", staffToken, nil)
		expectAPI[snapshot](t, rec, http.StatusOK)
		if strings.Contains(rec.Body.String(), "138 1234 5678") || strings.Contains(rec.Body.String(), "13812345678") {
			t.Fatalf("grouped phone number leaked in staff history after day 8 purge")
		}
	})
}
