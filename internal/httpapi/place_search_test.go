package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type kakaoTransport func(*http.Request) (*http.Response, error)

func (f kakaoTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestKakaoPlaceSearch(t *testing.T) {
	s := New(Options{Regions: regions, KakaoRESTKey: "test-key"})
	e := env{h: s.Handler()}
	status, calls := http.StatusOK, 0
	s.kakaoHTTP.Transport = kakaoTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Host != "dapi.kakao.com" || r.URL.Path != "/v2/local/search/keyword.json" ||
			r.URL.Query().Get("query") == "" || r.Header.Get("Authorization") != "KakaoAK test-key" {
			t.Fatal("unexpected upstream request")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"documents":[
			{"id":"bad","place_name":"잘못된 좌표","x":"126.9726","y":"NaN"},
			{"id":"outside","place_name":"예보 범위 밖","x":"0","y":"0"},
			{"id":"1","place_name":"서울역","road_address_name":"서울 용산구 한강대로 405","address_name":"서울 용산구 동자동","x":"126.9726","y":"37.5547"},
			{"id":"2","place_name":"서울역","address_name":"서울 중구 봉래동","x":"126.973","y":"37.555"}
		]}`))}, nil
	})
	get := func(path, q string) (int, []regionJSON) {
		t.Helper()
		w := e.get(path+"?q="+url.QueryEscape(q), "")
		var out struct{ Items []regionJSON }
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return w.Code, out.Items
	}
	if code, items := get("/api/regions", "서교동"); code != 200 || len(items) == 0 || items[0].Code != "1144066000" || calls != 0 {
		t.Fatalf("regions must stay local: code=%d items=%+v calls=%d", code, items, calls)
	}
	if code, items := get("/api/search", "서울역"); code != 200 || len(items) != 2 ||
		items[0].PlaceID != "1" || items[0].Code != "" || items[0].Name != "서울역" ||
		items[0].NX != 60 || items[0].NY != 126 || items[0].Full != "서울 용산구 한강대로 405" ||
		items[1].PlaceID != "2" || items[1].Full != "서울 중구 봉래동" {
		t.Fatalf("place search: code=%d items=%+v", code, items)
	}
	status = http.StatusTooManyRequests
	if code, items := get("/api/search", "서교동"); code != 200 || len(items) == 0 || items[0].Code != "1144066000" {
		t.Fatalf("local fallback: code=%d items=%+v", code, items)
	}
	if code, _ := get("/api/search", "서울역"); code != http.StatusBadGateway {
		t.Fatalf("upstream failure without local match: %d", code)
	}
}
