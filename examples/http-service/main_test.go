package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRoutes(t *testing.T) {
	handler := newHandler()
	for _, tc := range []struct {
		path         string
		status       int
		field, value string
	}{
		{"/health", 200, "status", "ok"},
		{"/api/hello?name=Ada", 200, "message", "Hello, Ada!"},
		{"/missing", 404, "", ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if w.Code != tc.status {
				t.Fatalf("status = %d", w.Code)
			}
			if tc.field != "" {
				var body map[string]string
				if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body[tc.field] != tc.value {
					t.Fatalf("body = %v", body)
				}
			}
		})
	}
}
