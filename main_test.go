package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSignature(t *testing.T) {
	body := []byte(`{"ok":true}`)
	m := hmac.New(sha256.New, []byte("secret"))
	m.Write(body)
	want := "sha256=" + hex.EncodeToString(m.Sum(nil))
	if signature(body, "secret") != want {
		t.Fatal("signature mismatch")
	}
}
func TestUnauthorized(t *testing.T) {
	q := &Queue{token: "test-token"}
	r := httptest.NewRequest("POST", "/deliveries", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	q.api(w, r)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}
func TestEnqueueAndInspect(t *testing.T) {
	q := &Queue{token: "test-token", items: map[string]*Delivery{}, pending: make(chan string, 1)}
	r := httptest.NewRequest("POST", "/deliveries", strings.NewReader(`{"event":"created"}`))
	r.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	q.api(w, r)
	if w.Code != 202 {
		t.Fatal(w.Code)
	}
	id := <-q.pending
	if q.items[id].Status != "queued" {
		t.Fatal("not queued")
	}
}
func TestRejectInvalidJSON(t *testing.T) {
	q := &Queue{token: "test-token", items: map[string]*Delivery{}, pending: make(chan string, 1)}
	r := httptest.NewRequest("POST", "/deliveries", strings.NewReader(`not json`))
	r.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	q.api(w, r)
	if w.Code != 400 || len(q.items) != 0 {
		t.Fatal("invalid JSON accepted")
	}
}
