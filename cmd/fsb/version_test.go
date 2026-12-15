package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"go.uber.org/zap"
)

func TestUltraVersion(t *testing.T) {
	const expected = "3.2.0-Ultra"
	if rootCmd.Version != expected {
		t.Errorf("CLI version %q, want %s", rootCmd.Version, expected)
	}
	w := httptest.NewRecorder()
	getRouter(zap.NewNop()).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	var response struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || response.Version != expected {
		t.Fatalf("GET / returned %d %s", w.Code, w.Body)
	}
}
