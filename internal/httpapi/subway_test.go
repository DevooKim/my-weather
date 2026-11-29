package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type subwayTransport func(*http.Request) (*http.Response, error)

func (f subwayTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSubwayArrivals(t *testing.T) {
	t.Setenv("SEOUL_SUBWAY_KEY", "test-key")
	old := subwayHTTP
	subwayHTTP = &http.Client{Transport: subwayTransport(func(r *http.Request) (*http.Response, error) {
		if !strings.Contains(r.URL.Path, "/test-key/json/realtimeStationArrival/0/99/가산디지털단지") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"errorMessage":{"status":200},"realtimeArrivalList":[{"subwayId":"1001","updnLine":"상행","bstatnNm":"청량리","arvlMsg2":"2분 후 도착"},{"subwayId":"1007","updnLine":"하행","bstatnNm":"부평구청","arvlMsg2":"곧 도착"}]}`)), Header: make(http.Header)}, nil
	})}
	t.Cleanup(func() { subwayHTTP = old })
	w := httptest.NewRecorder()
	(&Server{}).subwayArrivals(w, httptest.NewRequest("GET", "/api/transit/subway?station=가산디지털단지&line=7", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "부평구청") || strings.Contains(w.Body.String(), "청량리") {
		t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
	}
}
