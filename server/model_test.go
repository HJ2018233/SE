package main

import (
	"strings"
	"testing"
)

func TestCleanTextAndMultilineText(t *testing.T) {
	if got := cleanText("  单行\t文本  ", 20); got != "" {
		t.Fatalf("cleanText should reject tab, got %q", got)
	}
	if got := cleanText("第一行\n第二行", 20); got != "" {
		t.Fatalf("cleanText should reject newline, got %q", got)
	}

	if got := cleanMultilineText("  第一行\r\n第二行\r第三行\t附注  ", 40); got != "第一行\n第二行\n第三行\t附注" {
		t.Fatalf("unexpected cleanMultilineText result: %q", got)
	}
	if got := cleanMultilineText("非法\x00字符", 40); got != "" {
		t.Fatalf("cleanMultilineText should reject NUL byte, got %q", got)
	}
	if got := cleanMultilineText(strings.Repeat("字", 11), 10); got != "" {
		t.Fatalf("cleanMultilineText should enforce rune limit, got %q", got)
	}
}

func TestAuthorizedCommandBoundaries(t *testing.T) {
	adminAcct := account{ID: "U1", Role: admin, Enabled: true}
	staffAcct := account{ID: "U2", Role: staff, Hotel: "qt", Enabled: true}
	custAcct := account{ID: "U3", Role: customer, Enabled: true}

	if authorizedCommand(adminAcct, command{Action: "calendar", Hotel: "qt", Room: "qt-garden"}) {
		t.Fatal("admin should not be authorized for calendar command")
	}
	if !authorizedCommand(staffAcct, command{Action: "calendar", Hotel: "qt", Room: "qt-garden"}) {
		t.Fatal("staff should be authorized for calendar command")
	}
	if !authorizedCommand(adminAcct, command{Action: "hotel"}) {
		t.Fatal("admin should be authorized to create hotel")
	}
	if authorizedCommand(adminAcct, command{Action: "hotel", Hotel: "qt"}) {
		t.Fatal("admin should not be authorized to update existing hotel profile")
	}
	if !authorizedCommand(staffAcct, command{Action: "hotel", Hotel: "qt"}) {
		t.Fatal("staff should be authorized to update own hotel profile")
	}
	if !authorizedCommand(adminAcct, command{Action: "incident_close", ID: "EV1"}) {
		t.Fatal("admin should be authorized for incident_close")
	}
	if authorizedCommand(custAcct, command{Action: "incident_close", ID: "EV1"}) {
		t.Fatal("customer should not be authorized for incident_close")
	}
}

func TestValidateListenAddress(t *testing.T) {
	cases := []struct {
		name      string
		address   string
		cert      string
		key       string
		allowHTTP bool
		wantErr   bool
	}{
		{name: "loopback_ip_http", address: "127.0.0.1:8080"},
		{name: "localhost_http", address: "localhost:8080"},
		{name: "all_interfaces_rejected_by_default", address: "0.0.0.0:8080", wantErr: true},
		{name: "all_interfaces_with_allow_http", address: "0.0.0.0:8080", allowHTTP: true},
		{name: "all_interfaces_with_tls", address: "0.0.0.0:8443", cert: "cert.pem", key: "key.pem"},
		{name: "partial_tls_rejected", address: "127.0.0.1:8080", cert: "cert.pem", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateListenAddress(tc.address, tc.cert, tc.key, tc.allowHTTP)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validateListenAddress(%q, %q, %q, %t) err = %v, wantErr = %t",
					tc.address, tc.cert, tc.key, tc.allowHTTP, err, tc.wantErr)
			}
		})
	}
}

func TestEnvBool(t *testing.T) {
	const key = "HOTEL_TEST_ENV_BOOL"
	cases := []struct {
		name  string
		value string
		set   bool
		want  bool
	}{
		{name: "unset", set: false, want: false},
		{name: "zero", set: true, value: "0", want: false},
		{name: "false", set: true, value: "false", want: false},
		{name: "one", set: true, value: "1", want: true},
		{name: "true_lower", set: true, value: "true", want: true},
		{name: "true_padded_upper", set: true, value: " TRUE ", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.set {
				t.Setenv(key, tc.value)
			} else {
				t.Setenv(key, "")
			}
			if got := envBool(key); got != tc.want {
				t.Fatalf("envBool(%q=%q) = %t, want %t", key, tc.value, got, tc.want)
			}
		})
	}
}
