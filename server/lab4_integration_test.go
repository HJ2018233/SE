package main

// Lab4 集成测试：自底向上（Bottom-up）逐层组装 9 个服务端模块。
//
// 模块与集成顺序（每一阶段在上一阶段已验证的模块之上加入新模块）：
//
//	阶段 1  store.go    数据访问与事务（迁移、示例数据、加锁、完整性校验）
//	        auth.go     认证与会话（注册、登录、会话令牌解析 actor）
//	阶段 2  commands.go 命令鉴权、酒店范围校验与分派、幂等键
//	        catalog.go  房量价格日历维护
//	阶段 3  queries.go  搜索、逐晚报价、订单查询与角色快照
//	阶段 4  orders.go   整段预订与订单状态机（确认、入住、退房）
//	阶段 5  stats.go    间夜与金额统计
//	        incidents.go 异常影响预览、登记异常并停售
//	阶段 6  http.go     REST 路由、令牌提取、JSON 解码与错误映射（最顶层）
//
// 阶段 1～5 以测试代码直接调用 service 方法作为驱动模块（driver），
// 阶段 6 再用真实 HTTP 处理器替换驱动，验证同一业务数据经路由层的表现。
// 依赖：HOTEL_TEST_DATABASE_URL 指向的 PostgreSQL（未设置时跳过）。

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func wantProblem(t *testing.T, err error, status int, code string) {
	t.Helper()
	p := asProblem(err)
	if p == nil {
		t.Fatalf("expected *problem with status %d, got %v", status, err)
	}
	if p.Status != status || (code != "" && p.Code != code) {
		t.Fatalf("expected problem status=%d code=%q, got status=%d code=%q (%s)", status, code, p.Status, p.Code, p.Text)
	}
}

func TestLab4IntegrationBottomUpNineModules(t *testing.T) {
	s, setClock := postgresTestService(t) // 时钟固定为 2027-03-01 12:00（北京时间）
	ctx := context.Background()

	signIn := func(t *testing.T, user, password string, register bool) string {
		t.Helper()
		res, err := s.signIn(ctx, credentials{Username: user, Password: password}, register)
		if err != nil {
			t.Fatalf("signIn(%s, register=%v): %v", user, register, err)
		}
		return res.Token
	}

	const (
		hotelID   = "qt"
		roomID    = "qt-garden"
		custUser  = "lab4-it-guest"
		custPass  = "lab4-it-guest-pass"
		staffUser = "lab4-it-qt-staff"
		otherUser = "lab4-it-xw-staff"
		staffPass = "lab4-it-staff-pass"
		newPrice  = int64(66600) // 666.00 元，以“分”为单位
	)
	stayRange := stay{Room: roomID, Start: "2027-03-02", End: "2027-03-04", People: 2, Rooms: 1}

	var (
		custToken, adminToken, staffToken, otherToken string
		orderID, incidentID, incidentOrderID          string
		quoted                                        offer
	)

	// ---------------- 阶段 1：store + auth ----------------
	ok := t.Run("stage1_store_auth", func(t *testing.T) {
		// store：postgresTestService 已完成 migrate/seed/bootstrapAdmin，这里校验库存与订单完整性。
		if err := s.verifyStore(ctx); err != nil {
			t.Fatalf("verifyStore after migrate/seed: %v", err)
		}
		// auth：注册顾客、管理员登录、错误口令被拒绝。
		custToken = signIn(t, custUser, custPass, true)
		adminToken = signIn(t, "admin", "isolated-test-admin", false)
		_, err := s.signIn(ctx, credentials{Username: custUser, Password: "wrong-password!"}, false)
		wantProblem(t, err, http.StatusUnauthorized, "login")
		// auth + store：会话令牌可在事务中解析为账户角色。
		view, err := s.snapshot(ctx, custToken)
		if err != nil || view.Account == nil || view.Account.Role != customer {
			t.Fatalf("customer session not resolved: account=%+v err=%v", view.Account, err)
		}
	})
	if !ok {
		t.FailNow()
	}

	// ---------------- 阶段 2：+ commands + catalog ----------------
	ok = t.Run("stage2_commands_catalog", func(t *testing.T) {
		// commands：管理员分配两家酒店的工作人员；顾客无权分配。
		for _, u := range []struct{ name, hotel string }{{staffUser, hotelID}, {otherUser, "xw"}} {
			if _, err := s.execute(ctx, adminToken, command{Action: "staff_create",
				User: credentials{Username: u.name, Password: staffPass, Hotel: u.hotel}}); err != nil {
				t.Fatalf("staff_create %s: %v", u.name, err)
			}
		}
		_, err := s.execute(ctx, custToken, command{Action: "staff_create",
			User: credentials{Username: "lab4-it-evil", Password: staffPass, Hotel: hotelID}})
		wantProblem(t, err, http.StatusForbidden, "")
		staffToken = signIn(t, staffUser, staffPass, false)
		otherToken = signIn(t, otherUser, staffPass, false)

		// catalog：读取当前日历版本，由本店工作人员把两晚房量改为 2 间、单价改为 666.00 元。
		view, err := s.snapshot(ctx, staffToken)
		if err != nil {
			t.Fatal(err)
		}
		var changes []calendarChange
		for _, d := range []string{"2027-03-02", "2027-03-03"} {
			cur := view.Calendar[hotelID+"/"+roomID+"/"+d]
			changes = append(changes, calendarChange{Date: d,
				calendarEntry: calendarEntry{Total: 2, Price: newPrice, Version: cur.Version}})
		}
		calendarCmd := command{Action: "calendar", Hotel: hotelID, Room: roomID, Calendar: changes}
		// commands 的鉴权与酒店范围：顾客 403、他店工作人员 403。
		_, err = s.execute(ctx, custToken, calendarCmd)
		wantProblem(t, err, http.StatusForbidden, "")
		_, err = s.execute(ctx, otherToken, calendarCmd)
		wantProblem(t, err, http.StatusForbidden, "")
		if _, err = s.execute(ctx, staffToken, calendarCmd); err != nil {
			t.Fatalf("calendar update by own staff: %v", err)
		}
		// catalog 乐观版本：用旧版本重复提交整批被拒绝。
		_, err = s.execute(ctx, staffToken, calendarCmd)
		wantProblem(t, err, http.StatusConflict, "calendar_conflict")
	})
	if !ok {
		t.FailNow()
	}

	// ---------------- 阶段 3：+ queries ----------------
	ok = t.Run("stage3_queries", func(t *testing.T) {
		// queries + catalog：搜索结果与报价反映阶段 2 写入的日历。
		offers, err := s.search(ctx, url.Values{"city": {"南京"}, "start": {stayRange.Start},
			"end": {stayRange.End}, "people": {"2"}, "rooms": {"1"}})
		if err != nil {
			t.Fatalf("search: %v", err)
		}
		found := false
		for _, o := range offers {
			if o.Hotel == hotelID && o.Room == roomID {
				found = o.Total == 2*newPrice
			}
		}
		if !found {
			t.Fatalf("search did not return %s/%s at the updated price: %+v", hotelID, roomID, offers)
		}
		quoted, err = s.quote(ctx, "", hotelID, "", stayRange)
		if err != nil {
			t.Fatalf("quote: %v", err)
		}
		if quoted.Available != 2 || len(quoted.Nights) != 2 || quoted.Nights[0].Price != newPrice {
			t.Fatalf("unexpected quote after calendar change: %+v", quoted)
		}
	})
	if !ok {
		t.FailNow()
	}

	// ---------------- 阶段 4：+ orders ----------------
	ok = t.Run("stage4_orders", func(t *testing.T) {
		book := command{Action: "book", Key: "lab4-it-book-0001", Hotel: hotelID, Booking: booking{
			stay: stayRange, Name: "集成测试顾客", Phone: "13812345678", Nights: quoted.Nights}}
		placed, err := s.execute(ctx, custToken, book)
		if err != nil {
			t.Fatalf("book: %v", err)
		}
		orderID = placed.ID
		if placed.Order == nil || placed.Order.Status != pending ||
			placed.Order.Occupancy["2027-03-02"] != held || placed.Order.Occupancy["2027-03-03"] != held {
			t.Fatalf("unexpected placed order: %+v", placed.Order)
		}
		// commands 幂等：同一操作键重放返回同一订单，不重复占用库存。
		replay, err := s.execute(ctx, custToken, book)
		if err != nil || replay.ID != orderID {
			t.Fatalf("idempotent replay returned id=%q err=%v, want %q", replay.ID, err, orderID)
		}
		// queries + orders：可订间数由 2 降为 1。
		after, err := s.quote(ctx, "", hotelID, "", stayRange)
		if err != nil || after.Available != 1 {
			t.Fatalf("available after booking = %d (err=%v), want 1", after.Available, err)
		}
		// orders 权限：他店工作人员看不到该订单（404），顾客不能自行确认（403）。
		_, err = s.execute(ctx, otherToken, command{Action: "transition", ID: orderID, Mode: confirmed, Key: "lab4-it-xw-confirm"})
		wantProblem(t, err, http.StatusNotFound, "")
		_, err = s.execute(ctx, custToken, command{Action: "transition", ID: orderID, Mode: confirmed, Key: "lab4-it-cust-confirm"})
		wantProblem(t, err, http.StatusForbidden, "")

		// orders 状态机：确认 -> 入住 -> 退房，逐晚占用状态随之变化。
		res, err := s.execute(ctx, staffToken, command{Action: "transition", ID: orderID, Mode: confirmed, Key: "lab4-it-confirm"})
		if err != nil || res.Order.Status != confirmed || res.Order.Occupancy["2027-03-02"] != promised {
			t.Fatalf("confirm: order=%+v err=%v", res.Order, err)
		}
		setClock(time.Date(2027, 3, 2, 14, 0, 0, 0, beijing))
		staffToken = signIn(t, staffUser, staffPass, false)
		res, err = s.execute(ctx, staffToken, command{Action: "transition", ID: orderID, Mode: staying, Key: "lab4-it-checkin"})
		if err != nil || res.Order.Status != staying || res.Order.Occupancy["2027-03-02"] != inHouse {
			t.Fatalf("check-in: order=%+v err=%v", res.Order, err)
		}
		setClock(time.Date(2027, 3, 4, 11, 0, 0, 0, beijing))
		staffToken = signIn(t, staffUser, staffPass, false)
		res, err = s.execute(ctx, staffToken, command{Action: "transition", ID: orderID, Mode: checkedOut, Key: "lab4-it-checkout"})
		if err != nil || res.Order.Status != checkedOut ||
			res.Order.Occupancy["2027-03-02"] != consumed || res.Order.Occupancy["2027-03-03"] != consumed {
			t.Fatalf("check-out: order=%+v err=%v", res.Order, err)
		}
		// queries：顾客读取自己的订单详情（含完整联系方式）。
		custToken = signIn(t, custUser, custPass, false)
		detail, err := s.orderDetail(ctx, custToken, orderID)
		if err != nil || detail.Status != checkedOut || detail.Phone != "13812345678" {
			t.Fatalf("orderDetail: %+v err=%v", detail, err)
		}
	})
	if !ok {
		t.FailNow()
	}

	// ---------------- 阶段 5：+ stats + incidents ----------------
	ok = t.Run("stage5_stats_incidents", func(t *testing.T) {
		// stats：退房后两晚均计入已消费间夜与约定金额。
		st, err := s.stats(ctx, staffToken, url.Values{"start": {stayRange.Start}, "end": {stayRange.End}, "room": {roomID}})
		if err != nil {
			t.Fatalf("stats: %v", err)
		}
		if st.Consumed != 2 || st.Amount != 2*newPrice {
			t.Fatalf("stats consumed=%d amount=%d, want 2 and %d", st.Consumed, st.Amount, 2*newPrice)
		}
		_, err = s.stats(ctx, custToken, url.Values{"start": {stayRange.Start}, "end": {stayRange.End}})
		wantProblem(t, err, http.StatusForbidden, "")

		// incidents：顾客再订 03-10 一晚，工作人员预览影响订单并登记异常停售。
		later := stay{Room: roomID, Start: "2027-03-10", End: "2027-03-11", People: 1, Rooms: 1}
		offer, err := s.quote(ctx, "", hotelID, "", later)
		if err != nil {
			t.Fatalf("quote later stay: %v", err)
		}
		placed, err := s.execute(ctx, custToken, command{Action: "book", Key: "lab4-it-book-0002", Hotel: hotelID,
			Booking: booking{stay: later, Name: "集成测试顾客", Phone: "13812345678", Nights: offer.Nights}})
		if err != nil {
			t.Fatalf("book later stay: %v", err)
		}
		incidentOrderID = placed.ID
		preview, err := s.previewIncident(ctx, staffToken, url.Values{"hotel": {hotelID}, "room": {roomID},
			"start": {later.Start}, "end": {later.End}})
		if err != nil || preview.Count != 1 {
			t.Fatalf("previewIncident count=%d err=%v, want 1", preview.Count, err)
		}
		otherToken = signIn(t, otherUser, staffPass, false) // 03-01 签发的会话 12 小时后已过期，重新登录
		_, err = s.previewIncident(ctx, otherToken, url.Values{"hotel": {hotelID}, "start": {later.Start}, "end": {later.End}})
		wantProblem(t, err, http.StatusForbidden, "") // 他店工作人员不能预览本店异常影响
		ev, err := s.execute(ctx, staffToken, command{Action: "incident_open", Hotel: hotelID,
			Incident: incident{Room: roomID, Start: later.Start, End: later.End, Title: "Lab4 临时检修", Reason: "集成测试：供水检修"}})
		if err != nil {
			t.Fatalf("incident_open: %v", err)
		}
		incidentID = ev.ID
		// incidents + catalog + queries：停售后同日期报价不可订。
		_, err = s.quote(ctx, "", hotelID, "", later)
		wantProblem(t, err, http.StatusConflict, "unavailable")
		// incidents + orders：受影响订单关联到该异常。
		linked, err := s.orderDetail(ctx, custToken, incidentOrderID)
		if err != nil || linked.Incident != incidentID {
			t.Fatalf("incident link: order incident=%q err=%v, want %q", linked.Incident, err, incidentID)
		}
	})
	if !ok {
		t.FailNow()
	}

	// ---------------- 阶段 6：+ http（顶层路由替换测试驱动） ----------------
	t.Run("stage6_http_routes", func(t *testing.T) {
		h := s.routes(t.TempDir(), nil)
		// 未携带令牌访问订单详情：401。
		expectAPI[problem](t, callAPI(h, http.MethodGet, "/api/orders/"+orderID, "", nil), http.StatusUnauthorized)
		// 顾客经 HTTP 读取同一订单，与 service 层结果一致。
		viaHTTP := expectAPI[order](t, callAPI(h, http.MethodGet, "/api/orders/"+orderID, custToken, nil), http.StatusOK)
		if viaHTTP.Status != checkedOut || viaHTTP.ID != orderID {
			t.Fatalf("GET /api/orders/{id} = %+v", viaHTTP)
		}
		// 工作人员快照中可见进行中的异常，联系人原文不出现在列表投影中。
		staffView := callAPI(h, http.MethodGet, "/api/state", staffToken, nil)
		view := expectAPI[snapshot](t, staffView, http.StatusOK)
		hasIncident := false
		for _, i := range view.Incidents {
			hasIncident = hasIncident || i.ID == incidentID
		}
		if !hasIncident || strings.Contains(staffView.Body.String(), "13812345678") {
			t.Fatalf("staff snapshot incident=%v or leaked phone", hasIncident)
		}
		// 统计接口经路由层返回与阶段 5 相同的数据。
		st := expectAPI[statistics](t, callAPI(h, http.MethodGet,
			"/api/stats?start=2027-03-02&end=2027-03-04&room="+roomID, staffToken, nil), http.StatusOK)
		if st.Consumed != 2 || st.Amount != 2*newPrice {
			t.Fatalf("GET /api/stats consumed=%d amount=%d", st.Consumed, st.Amount)
		}
		// http 解码：非法 JSON 返回 400，不进入命令分派。
		rec := callAPI(h, http.MethodPost, "/api/commands", staffToken, "not-an-object")
		expectAPI[problem](t, rec, http.StatusBadRequest)
		// store：全流程结束后库存与订单完整性约束仍成立。
		if err := s.verifyStore(ctx); err != nil {
			t.Fatalf("verifyStore after full flow: %v", err)
		}
	})
}
