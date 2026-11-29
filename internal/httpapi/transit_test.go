package httpapi

import "context"
import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTransitEndpoints(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "serviceKey=KEY%2B1") {
			t.Errorf("key was re-encoded: %s", r.URL.RawQuery)
		}
		q := r.URL.Query()
		if q.Get("_type") != "json" || q.Get("numOfRows") != "100" {
			t.Errorf("unexpected query: %s", r.URL.RawQuery)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/getCrdntPrxmtSttnList"):
			if q.Get("gpsLati") != "37.4" || q.Get("gpsLong") != "127.1" {
				t.Error("coordinates not forwarded")
			}
			fmt.Fprint(w, `{"response":{"header":{"resultCode":"00"},"body":{"totalCount":1,"items":{"item":{"nodeid":"GGB206000567","nodenm":"SK플래닛","citycode":31020}}}}}`)
		case strings.HasSuffix(r.URL.Path, "/getSttnNoList"):
			if q.Get("cityCode") != "31020" || q.Get("nodeNo") != "07513" {
				t.Errorf("unexpected stop search: %s", r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"response":{"header":{"resultCode":"00"},"body":{"totalCount":1,"items":{"item":{"nodeid":"GGB206000567","nodenm":"SK플래닛","nodeno":7513}}}}}`)
		case strings.HasSuffix(r.URL.Path, "/getSttnAcctoArvlPrearngeInfoList"):
			if q.Get("nodeId") != "GGB206000567" {
				t.Error("node not forwarded")
			}
			fmt.Fprint(w, `{"response":{"header":{"resultCode":"00"},"body":{"totalCount":2,"items":{"item":[{"routeno":9007,"arrtime":120,"arrprevstationcnt":2},{"routeno":"판교1","arrtime":"40","arrprevstationcnt":"1"}]}}}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()
	h := New(Options{TransitKey: "KEY%2B1", TransitBaseURL: upstream.URL}).Handler()
	for _, tc := range []struct{ path, want string }{
		{"/api/transit/stops?lat=37.4&lon=127.1", `"id":"GGB206000567","cityCode":31020,"name":"SK플래닛","number":""`},
		{"/api/transit/stops?cityCode=31020&number=07513", `"number":"07513"`},
		{"/api/transit/arrivals?cityCode=31020&nodeId=GGB206000567", `"route":"9007","seconds":120,"remainingStops":2`},
	} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest("GET", tc.path, nil))
		if r.Code != 200 || !strings.Contains(r.Body.String(), tc.want) {
			t.Errorf("%s: %d %s", tc.path, r.Code, r.Body.String())
		}
	}
}

func TestTransitFailuresAndEmpty(t *testing.T) {
	body, status := `{"response":{"header":{"resultCode":"00"},"body":{"totalCount":0,"items":""}}}`, 200
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status); fmt.Fprint(w, body) }))
	defer upstream.Close()
	h := New(Options{TransitKey: "KEY", TransitBaseURL: upstream.URL}).Handler()
	request := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest("GET", path, nil))
		return r
	}
	if r := request("/api/transit/stops?lat=37&lon=127"); r.Code != 200 || !strings.Contains(r.Body.String(), `"stops":[]`) {
		t.Fatalf("empty: %d %s", r.Code, r.Body.String())
	}
	for _, path := range []string{"/api/transit/stops?lat=NaN&lon=127", "/api/transit/stops?cityCode=0&number=07513", "/api/transit/arrivals?cityCode=31020"} {
		if r := request(path); r.Code != 400 {
			t.Errorf("%s: %d", path, r.Code)
		}
	}
	body = `{"response":{"header":{"resultCode":"30"}}}`
	if r := request("/api/transit/stops?lat=37&lon=127"); r.Code != 502 {
		t.Errorf("upstream error: %d", r.Code)
	}
	status = 500
	if r := request("/api/transit/arrivals?cityCode=31020&nodeId=x"); r.Code != 502 {
		t.Errorf("upstream status: %d", r.Code)
	}
	missing := New(Options{}).Handler()
	r := httptest.NewRecorder()
	missing.ServeHTTP(r, httptest.NewRequest("GET", "/api/transit/stops?lat=37&lon=127", nil))
	if r.Code != 503 {
		t.Errorf("missing key: %d", r.Code)
	}
}

func TestTransitPaginationAndCancellation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("pageNo") == "1" {
			fmt.Fprint(w, `{"response":{"header":{"resultCode":"00"},"body":{"totalCount":2,"items":{"item":{"routeno":"1","arrtime":1,"arrprevstationcnt":1}}}}}`)
		} else {
			fmt.Fprint(w, `{"response":{"header":{"resultCode":"00"},"body":{"totalCount":2,"items":{"item":{"routeno":"9007","arrtime":2,"arrprevstationcnt":2}}}}}`)
		}
	}))
	defer upstream.Close()
	h := New(Options{TransitKey: "KEY", TransitBaseURL: upstream.URL}).Handler()
	path := "/api/transit/arrivals?cityCode=31020&nodeId=x"
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", path, nil))
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"route":"9007"`) {
		t.Errorf("pagination: %d %s", r.Code, r.Body.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r = httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", path, nil).WithContext(ctx))
	if r.Code != 502 {
		t.Errorf("cancelled: %d", r.Code)
	}
}
