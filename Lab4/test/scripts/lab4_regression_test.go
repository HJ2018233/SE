package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
