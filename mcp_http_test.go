package gockup

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPOverHTTP(t *testing.T) {
	srv := httptest.NewServer(NewRegistry().MCPHandler(testDB(t)))
	defer srv.Close()
	post := func(body, origin string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}

	resp := post(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "http://localhost:3000")
	var got struct {
		ID     int `json:"id"`
		Result struct {
			Tools []struct{ Name string } `json:"tools"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil || resp.StatusCode != http.StatusOK || got.ID != 1 || len(got.Result.Tools) == 0 {
		t.Errorf("tools/list: %d %+v %v", resp.StatusCode, got, err)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("content type %q", ct)
	}
	if resp := post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, ""); resp.StatusCode != http.StatusAccepted {
		t.Errorf("a notification: %d, want 202", resp.StatusCode)
	}
	if resp := post(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, "https://evil.example"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("another origin: %d, want 403", resp.StatusCode)
	}
	if resp := post(`{nope`, ""); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad JSON: %d, want 400", resp.StatusCode)
	}
	get, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	get.Body.Close()
	if get.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d, want 405", get.StatusCode)
	}
}
