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

func TestLab4DeepSeekRealFixesWithDB(t *testing.T) {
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
	custToken := login("/api/register", "lab4-ds-guest", "lab4-ds-guest-pass")
	expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", adminToken, command{
		Action: "staff_create",
		User:   credentials{Username: "lab4-ds-staff", Password: "lab4-ds-staff-pass", Hotel: "qt"},
	}), http.StatusOK)
	staffToken := login("/api/login", "lab4-ds-staff", "lab4-ds-staff-pass")

	t.Run("ds5_seed_weekend_surcharge_on_non_monday", func(t *testing.T) {
		// 使用独立测试库并从周三 2027-03-03 开始 seed，核对周六/周日加价而周一/周二不加价。
		s2, setClock2 := postgresTestService(t)
		if _, err := s2.pool.Exec(ctx, "TRUNCATE hotels CASCADE"); err != nil {
			t.Fatalf("truncate hotels: %v", err)
		}
		setClock2(time.Date(2027, 3, 3, 12, 0, 0, 0, beijing)) // Wednesday
		if err := s2.seed(ctx); err != nil {
			t.Fatalf("seed on wednesday: %v", err)
		}
		view, err := s2.snapshot(ctx, "")
		if err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		sat := view.Calendar["qt/qt-garden/2027-03-06"].Price // Saturday
		sun := view.Calendar["qt/qt-garden/2027-03-07"].Price // Sunday
		mon := view.Calendar["qt/qt-garden/2027-03-08"].Price // Monday
		tue := view.Calendar["qt/qt-garden/2027-03-09"].Price // Tuesday
		if sat != 49800 || sun != 49800 || mon != 46800 || tue != 46800 {
			t.Fatalf("wednesday seed prices wrong: sat=%d sun=%d mon=%d tue=%d, want 49800/49800/46800/46800",
				sat, sun, mon, tue)
		}
	})

	t.Run("ds6_incident_resume_preserves_manual_stop", func(t *testing.T) {
		view := expectAPI[snapshot](t, callAPI(handler, http.MethodGet, "/api/state", staffToken, nil), http.StatusOK)
		d5 := view.Calendar["qt/qt-garden/2027-03-05"]
		expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", staffToken, command{
			Action: "calendar",
			Hotel:  "qt",
			Room:   "qt-garden",
			Calendar: []calendarChange{{
				Date:          "2027-03-05",
				calendarEntry: calendarEntry{Total: d5.Total, Price: d5.Price, Stopped: true, Version: d5.Version},
			}},
		}), http.StatusOK)

		ev := expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", staffToken, command{
			Action: "incident_open",
			Hotel:  "qt",
			Incident: incident{
				Room:   "qt-garden",
				Start:  "2027-03-05",
				End:    "2027-03-07",
				Title:  "局部检修",
				Reason: "测试人工停售保留",
			},
		}), http.StatusOK)

		expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", staffToken, command{
			Action: "incident_close",
			ID:     ev.ID,
			Mode:   "resume",
		}), http.StatusOK)

		after := expectAPI[snapshot](t, callAPI(handler, http.MethodGet, "/api/state", staffToken, nil), http.StatusOK)
		if !after.Calendar["qt/qt-garden/2027-03-05"].Stopped {
			t.Fatal("manual stop on 2027-03-05 was cleared by incident_close resume")
		}
		if after.Calendar["qt/qt-garden/2027-03-06"].Stopped {
			t.Fatal("incident-originated stop on 2027-03-06 was not resumed")
		}
	})

	t.Run("ds7_staff_cannot_bypass_incident_via_reject_or_cancel", func(t *testing.T) {
		// 1) 待确认订单关联异常后，工作人员直接 transition(rejected) 必须被 409 incident 拦截。
		s1 := stay{Room: "qt-window", Start: "2027-03-12", End: "2027-03-13", People: 1, Rooms: 1}
		q1, err := s.quote(ctx, "", "qt", "", s1)
		if err != nil {
			t.Fatalf("quote s1: %v", err)
		}
		pendingOrd := expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", custToken, command{
			Action: "book",
			Key:    "lab4-ds7-pending-01",
			Hotel:  "qt",
			Booking: booking{
				stay: s1, Name: "异常测试一", Phone: "13800001111", Nights: q1.Nights,
			},
		}), http.StatusOK)

		// 2) 已确认订单也关联同一异常。
		s2 := stay{Room: "qt-window", Start: "2027-03-13", End: "2027-03-14", People: 1, Rooms: 1}
		q2, err := s.quote(ctx, "", "qt", "", s2)
		if err != nil {
			t.Fatalf("quote s2: %v", err)
		}
		confOrd := expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", custToken, command{
			Action: "book",
			Key:    "lab4-ds7-confirmed-01",
			Hotel:  "qt",
			Booking: booking{
				stay: s2, Name: "异常测试二", Phone: "13800002222", Nights: q2.Nights,
			},
		}), http.StatusOK)
		expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", staffToken, command{
			Action: "transition", ID: confOrd.ID, Mode: confirmed, Key: "lab4-ds7-confirm-01",
		}), http.StatusOK)

		expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", staffToken, command{
			Action: "incident_open",
			Hotel:  "qt",
			Incident: incident{
				Room:   "qt-window",
				Start:  "2027-03-12",
				End:    "2027-03-14",
				Title:  "窗景房停业检修",
				Reason: "验证工作人员不能绕过异常处置",
			},
		}), http.StatusOK)

		// 尝试直接拒绝待确认单 -> 应报 409 incident。
		rejProb := expectAPI[problem](t, callAPI(handler, http.MethodPost, "/api/commands", staffToken, command{
			Action: "transition", ID: pendingOrd.ID, Mode: rejected, Key: "lab4-ds7-bypass-rej", Note: "尝试绕过拒绝",
		}), http.StatusConflict)
		if rejProb.Code != "incident" {
			t.Fatalf("expected incident conflict on reject, got %+v", rejProb)
		}

		// 将时钟推进至已确认单离店日 12 点后，尝试直接取消 -> 应报 409 incident。
		setClock(time.Date(2027, 3, 14, 13, 0, 0, 0, beijing))
		staffToken = login("/api/login", "lab4-ds-staff", "lab4-ds-staff-pass")
		canProb := expectAPI[problem](t, callAPI(handler, http.MethodPost, "/api/commands", staffToken, command{
			Action: "transition", ID: confOrd.ID, Mode: cancelled, Key: "lab4-ds7-bypass-can", Note: "尝试绕过取消",
		}), http.StatusConflict)
		if canProb.Code != "incident" {
			t.Fatalf("expected incident conflict on cancel, got %+v", canProb)
		}
	})
}
