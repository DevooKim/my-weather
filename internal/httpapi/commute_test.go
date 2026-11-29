package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCommuteSchedule(t *testing.T) {
	t.Setenv("ODSAY_API_KEY", "secret+key")
	badRoute, noResult, notification := false, false, 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("apiKey") != "secret+key" {
			t.Error("key not encoded correctly")
		}
		switch r.URL.Path {
		case "/searchStation":
			if q.Get("stationClass") != "2" {
				t.Error("station class")
			}
			switch q.Get("stationName") {
			case "판교":
				fmt.Fprint(w, `{"result":{"station":[{"stationClass":2,"stationName":"판교","stationID":101,"type":109,"laneName":"신분당선"}]}}`)
			case "고속터미널":
				fmt.Fprint(w, `{"result":{"station":[{"stationClass":2,"stationName":"고속터미널","stationID":102,"type":7,"laneName":"7호선"}]}}`)
			case "도봉산":
				fmt.Fprint(w, `{"result":{"station":[{"stationClass":2,"stationName":"도봉산","stationID":103,"type":7,"laneName":"7호선"}]}}`)
			case "녹양":
				fmt.Fprint(w, `{"result":{"station":[{"stationClass":2,"stationName":"녹양","stationID":104,"type":1,"laneName":"1호선"}]}}`)
			default:
				t.Error("unexpected station")
			}
		case "/subwayPathSchedule":
			if q.Get("EID") != "104" || q.Get("MID") != "103" || q.Get("DAY") != "3" || q.Get("TIME") != "0900" || q.Get("MODE") != "1" {
				t.Error("invalid schedule query", q)
			}
			start, first := "고속터미널", ""
			if noResult {
				fmt.Fprint(w, `{"error":{"code":"-99","message":"검색결과가 없습니다."}}`)
				return
			}
			if q.Get("SID") == "101" {
				start = "논현"
				first = `{"movingType":1,"laneName":"신분당선","startName":"판교","endName":"논현","departureTime":"09:01:00","arrivalTime":"09:20:00","wayName":"신사"},{"movingType":2},`
			} else if q.Get("SID") != "102" {
				t.Error("invalid origin")
			}
			if badRoute {
				start = "다른역"
			}
			departure, secondDeparture := "09:01:00", "09:01:00"
			if first != "" {
				secondDeparture = "09:25:00"
			}
			fmt.Fprintf(w, `{"result":{"notificationCode":%d,"path":[{"info":{"departureTime":%q,"arrivalTime":"10:30:00"},"subPath":[%s{"movingType":1,"laneName":"7호선","startName":%q,"endName":"도봉산","departureTime":%q,"arrivalTime":"10:00:00","wayName":"장암"},{"movingType":2},{"movingType":1,"laneName":"1호선","startName":"도봉산","endName":"녹양","departureTime":"10:05:00","arrivalTime":"10:30:00","wayName":"소요산"}]}]}}`, notification, departure, first, start, secondDeparture)
		default:
			t.Error("unexpected upstream path")
		}
	}))
	defer upstream.Close()
	h := New(Options{CommuteBaseURL: upstream.URL}).Handler()
	request := func(origin string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest("GET", "/api/commute?origin="+origin+"&time=0900&day=3", nil))
		return r
	}
	for _, origin := range []string{"pangyo", "terminal"} {
		r := request(origin)
		if r.Code != 200 || !strings.Contains(r.Body.String(), `"destination":"소요산"`) || r.Header().Get("X-Transit-Data") != "schedule" {
			t.Errorf("%s: %d %s", origin, r.Code, r.Body.String())
		}
	}
	badRoute = true
	if r := request("pangyo"); r.Code != 200 || !strings.Contains(r.Body.String(), `"paths":[]`) {
		t.Errorf("wrong route: %d %s", r.Code, r.Body.String())
	}
	badRoute, notification = false, 2
	if r := request("terminal"); r.Code != 200 || !strings.Contains(r.Body.String(), `"paths":[]`) {
		t.Errorf("first train fallback: %d %s", r.Code, r.Body.String())
	}
	noResult = true
	if r := request("terminal"); r.Code != 200 || !strings.Contains(r.Body.String(), `"paths":[]`) {
		t.Errorf("no result: %d %s", r.Code, r.Body.String())
	}
	noResult = false
	t.Setenv("ODSAY_API_KEY", "")
	if r := request("pangyo"); r.Code != 503 || strings.Contains(r.Body.String(), "secret") {
		t.Errorf("missing key: %d %s", r.Code, r.Body.String())
	}
}

func TestCommuteErrors(t *testing.T) {
	t.Setenv("ODSAY_API_KEY", "secret")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "secret", 500) }))
	defer upstream.Close()
	h := New(Options{CommuteBaseURL: upstream.URL}).Handler()
	for _, tc := range []struct {
		query  string
		status int
	}{
		{"origin=other&time=0900&day=1", 400},
		{"origin=pangyo&time=2500&day=1", 400},
		{"origin=pangyo&time=0900&day=4", 400},
		{"origin=pangyo&time=0900&day=1", 502},
	} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest("GET", "/api/commute?"+tc.query, nil))
		if r.Code != tc.status || strings.Contains(r.Body.String(), "secret") {
			t.Errorf("%s: %d %s", tc.query, r.Code, r.Body.String())
		}
	}
}
