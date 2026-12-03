package main

import (
	"net/http"
	"testing"
	"time"
)

func TestLab4IntegrationEndToEndBookingFulfillment(t *testing.T) {
	s, setClock := postgresTestService(t)
	handler := s.routes(t.TempDir(), nil)

	login := func(path, username, password string) string {
		t.Helper()
		return expectAPI[signInResult](t, callAPI(handler, http.MethodPost, path, "", credentials{
			Username: username,
			Password: password,
		}), http.StatusOK).Token
	}

	// 1. 自底向上组装真实 PostgreSQL + service + routes，注册顾客并登录管理员。
	custToken := login("/api/register", "lab4-guest", "lab4-guest-password")
	adminToken := login("/api/login", "admin", "isolated-test-admin")

	// 2. 顾客搜索可订房型并获取逐晚报价（测试时钟在 2027-03-01 12:00）。
	searchURL := "/api/search?city=南京&start=2027-03-02&end=2027-03-04&people=2&rooms=1"
	offers := expectAPI[[]offer](t, callAPI(handler, http.MethodGet, searchURL, "", nil), http.StatusOK)
	if len(offers) == 0 {
		t.Fatal("expected at least one offer from seeded hotels")
	}
	var chosen offer
	for _, o := range offers {
		if o.Hotel == "qt" && o.Room == "qt-garden" {
			chosen = o
			break
		}
	}
	if chosen.Room == "" {
		t.Fatalf("expected qt/qt-garden offer in search results: %+v", offers)
	}

	quoteURL := "/api/quote?hotel=qt&room=qt-garden&start=2027-03-02&end=2027-03-04&people=2&rooms=1"
	quoted := expectAPI[offer](t, callAPI(handler, http.MethodGet, quoteURL, custToken, nil), http.StatusOK)
	if len(quoted.Nights) != 2 || quoted.Available < 1 {
		t.Fatalf("unexpected quote result: %+v", quoted)
	}
	beforeAvailable := quoted.Available

	// 3. 顾客提交预订，验证订单处于待确认且两晚均已预占。
	booked := expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", custToken, command{
		Action: "book",
		Key:    "lab4-integration-book-001",
		Hotel:  "qt",
		Booking: booking{
			stay:   stay{Room: "qt-garden", Start: "2027-03-02", End: "2027-03-04", People: 2, Rooms: 1},
			Name:   "黄佳测试",
			Phone:  "13812345678",
			Nights: quoted.Nights,
		},
	}), http.StatusOK)
	if booked.Order == nil || booked.Order.Status != pending {
		t.Fatalf("expected pending order, got %+v", booked.Order)
	}
	if booked.Order.Occupancy["2027-03-02"] != held || booked.Order.Occupancy["2027-03-03"] != held {
		t.Fatalf("expected held occupancy for both nights, got %+v", booked.Order.Occupancy)
	}

	afterBookQuote := expectAPI[offer](t, callAPI(handler, http.MethodGet, quoteURL, custToken, nil), http.StatusOK)
	if afterBookQuote.Available != beforeAvailable-1 {
		t.Fatalf("expected available rooms to drop from %d to %d, got %d", beforeAvailable, beforeAvailable-1, afterBookQuote.Available)
	}

	// 4. 管理员创建本店工作人员与他店工作人员，验证跨角色与跨店越权被拒绝。
	expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", adminToken, command{
		Action: "staff_create",
		User:   credentials{Username: "lab4-qt-staff", Password: "lab4-staff-password", Hotel: "qt"},
	}), http.StatusOK)
	expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", adminToken, command{
		Action: "staff_create",
		User:   credentials{Username: "lab4-xw-staff", Password: "lab4-staff-password", Hotel: "xw"},
	}), http.StatusOK)
	qtStaffToken := login("/api/login", "lab4-qt-staff", "lab4-staff-password")
	xwStaffToken := login("/api/login", "lab4-xw-staff", "lab4-staff-password")

	// 顾客不能确认自己的订单（403）；他店工作人员不能操作 qt 酒店订单（404 隔离）。
	expectAPI[problem](t, callAPI(handler, http.MethodPost, "/api/commands", custToken, command{
		Action: "transition", ID: booked.ID, Mode: confirmed, Key: "lab4-cust-forbid-confirm",
	}), http.StatusForbidden)
	expectAPI[problem](t, callAPI(handler, http.MethodPost, "/api/commands", xwStaffToken, command{
		Action: "transition", ID: booked.ID, Mode: confirmed, Key: "lab4-xw-forbid-confirm",
	}), http.StatusNotFound)

	// 5. 本店工作人员依次确认接单、办理入住、办理退房。
	confirmedRes := expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", qtStaffToken, command{
		Action: "transition", ID: booked.ID, Mode: confirmed, Key: "lab4-staff-confirm-001",
	}), http.StatusOK)
	if confirmedRes.Order.Status != confirmed || confirmedRes.Order.Occupancy["2027-03-02"] != promised {
		t.Fatalf("unexpected confirmed state: %+v", confirmedRes.Order)
	}

	setClock(time.Date(2027, 3, 2, 14, 0, 0, 0, beijing))
	qtStaffToken = login("/api/login", "lab4-qt-staff", "lab4-staff-password")
	stayingRes := expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", qtStaffToken, command{
		Action: "transition", ID: booked.ID, Mode: staying, Key: "lab4-staff-checkin-001",
	}), http.StatusOK)
	if stayingRes.Order.Status != staying || stayingRes.Order.Occupancy["2027-03-02"] != inHouse {
		t.Fatalf("unexpected staying state: %+v", stayingRes.Order)
	}

	// 2027-03-04 退房，全部两晚均已消费，库存随之释放。
	setClock(time.Date(2027, 3, 4, 11, 0, 0, 0, beijing))
	qtStaffToken = login("/api/login", "lab4-qt-staff", "lab4-staff-password")
	outRes := expectAPI[result](t, callAPI(handler, http.MethodPost, "/api/commands", qtStaffToken, command{
		Action: "transition", ID: booked.ID, Mode: checkedOut, Key: "lab4-staff-checkout-001",
	}), http.StatusOK)
	if outRes.Order.Status != checkedOut ||
		outRes.Order.Occupancy["2027-03-02"] != consumed ||
		outRes.Order.Occupancy["2027-03-03"] != consumed {
		t.Fatalf("unexpected checkout state: %+v", outRes.Order)
	}
}
