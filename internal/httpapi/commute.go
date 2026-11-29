package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

var commuteHTTP = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type commuteStation struct {
	Class int    `json:"stationClass"`
	Name  string `json:"stationName"`
	ID    int    `json:"stationID"`
	Type  int    `json:"type"`
	Lane  string `json:"laneName"`
}

type commuteLeg struct {
	Line        string `json:"line"`
	From        string `json:"from"`
	To          string `json:"to"`
	Departure   string `json:"departure"`
	Arrival     string `json:"arrival"`
	Destination string `json:"destination"`
}

type commutePath struct {
	Departure string       `json:"departure"`
	Arrival   string       `json:"arrival"`
	Legs      []commuteLeg `json:"legs"`
}

type odsayPath struct {
	Info struct {
		Departure string `json:"departureTime"`
		Arrival   string `json:"arrivalTime"`
	} `json:"info"`
	SubPath []struct {
		MovingType  int    `json:"movingType"`
		Lane        string `json:"laneName"`
		Start       string `json:"startName"`
		End         string `json:"endName"`
		Departure   string `json:"departureTime"`
		Arrival     string `json:"arrivalTime"`
		Destination string `json:"wayName"`
	} `json:"subPath"`
}

func (s *Server) odsay(ctx context.Context, key, operation string, q url.Values, out any) (bool, error) {
	base := s.o.CommuteBaseURL
	if base == "" {
		base = "https://api.odsay.com/v1/api"
	}
	q.Set("apiKey", key)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/"+operation+"?"+q.Encode(), nil)
	if err != nil {
		return false, err
	}
	resp, err := commuteHTTP.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, errors.New("ODsay HTTP error")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 {
		return false, errors.New("ODsay response too large or unreadable")
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if json.Unmarshal(body, &envelope) != nil {
		return false, errors.New("invalid ODsay response")
	}
	if len(envelope.Error) != 0 && string(envelope.Error) != "null" {
		var e struct {
			Code json.RawMessage `json:"code"`
		}
		if json.Unmarshal(envelope.Error, &e) == nil && strings.Trim(string(e.Code), `"`) == "-99" && operation == "subwayPathSchedule" {
			return true, nil
		}
		return false, errors.New("ODsay error")
	}
	if len(envelope.Result) == 0 || string(envelope.Result) == "null" || json.Unmarshal(envelope.Result, out) != nil {
		return false, errors.New("missing ODsay result")
	}
	return false, nil
}

func (s *Server) commuteStation(ctx context.Context, key, name string, lineType int) (commuteStation, error) {
	var result struct {
		Stations []commuteStation `json:"station"`
	}
	_, err := s.odsay(ctx, key, "searchStation", url.Values{"stationName": {name}, "stationClass": {"2"}}, &result)
	if err != nil {
		return commuteStation{}, err
	}
	var found commuteStation
	for _, st := range result.Stations {
		if st.Class == 2 && st.Name == name && st.Type == lineType && st.ID > 0 && st.Lane != "" {
			if found.ID != 0 && (found.ID != st.ID || found.Lane != st.Lane) {
				return commuteStation{}, errors.New("ambiguous station")
			}
			found = st
		}
	}
	if found.ID == 0 {
		return found, errors.New("station not found")
	}
	return found, nil
}

func scheduleClock(v string) bool {
	if len(v) != 8 || v[2] != ':' || v[5] != ':' {
		return false
	}
	_, err := time.Parse("15:04:05", v)
	return err == nil
}

func (s *Server) commute(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	origin, at, day := q.Get("origin"), q.Get("time"), q.Get("day")
	if (origin != "pangyo" && origin != "terminal") || len(at) != 4 || (day != "1" && day != "2" && day != "3") {
		writeErr(w, http.StatusBadRequest, "invalid_request", "출발역과 시간, 요일을 확인해 주세요.", 0)
		return
	}
	if _, err := time.Parse("1504", at); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "출발역과 시간, 요일을 확인해 주세요.", 0)
		return
	}
	key := os.Getenv("ODSAY_API_KEY")
	if key == "" {
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "시간표 API 키가 설정되지 않았어요.", 0)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	fail := func() {
		writeErr(w, http.StatusBadGateway, "upstream_error", "시간표 정보를 가져오지 못했어요.", 0)
	}
	startName, startType := "판교", 109
	if origin == "terminal" {
		startName, startType = "고속터미널", 7
	}
	start, err := s.commuteStation(ctx, key, startName, startType)
	if err != nil {
		fail()
		return
	}
	end, err := s.commuteStation(ctx, key, "녹양", 1)
	if err != nil {
		fail()
		return
	}
	via, err := s.commuteStation(ctx, key, "도봉산", 7)
	if err != nil {
		fail()
		return
	}
	var result struct {
		Notification *int        `json:"notificationCode"`
		Paths        []odsayPath `json:"path"`
	}
	empty, err := s.odsay(ctx, key, "subwayPathSchedule", url.Values{"SID": {strconv.Itoa(start.ID)}, "EID": {strconv.Itoa(end.ID)}, "MID": {strconv.Itoa(via.ID)}, "MODE": {"1"}, "DAY": {day}, "TIME": {at}}, &result)
	if err != nil || (!empty && result.Notification == nil) {
		fail()
		return
	}
	paths := make([]commutePath, 0)
	if !empty && *result.Notification == 0 {
		for _, p := range result.Paths {
			legs := make([]commuteLeg, 0, 3)
			valid := true
			for _, sub := range p.SubPath {
				if sub.MovingType == 2 || sub.MovingType == 3 {
					continue
				}
				if sub.MovingType != 1 {
					valid = false
					break
				}
				legs = append(legs, commuteLeg{sub.Lane, sub.Start, sub.End, sub.Departure, sub.Arrival, sub.Destination})
			}
			want := []commuteLeg{{Line: via.Lane, From: "고속터미널", To: "도봉산"}, {Line: end.Lane, From: "도봉산", To: "녹양"}}
			if origin == "pangyo" {
				want = []commuteLeg{{Line: start.Lane, From: "판교", To: "논현"}, {Line: via.Lane, From: "논현", To: "도봉산"}, {Line: end.Lane, From: "도봉산", To: "녹양"}}
			}
			if len(legs) != len(want) || !scheduleClock(p.Info.Departure) || !scheduleClock(p.Info.Arrival) || p.Info.Departure < at[:2]+":"+at[2:]+":00" {
				continue
			}
			for i, leg := range legs {
				if leg.Line != want[i].Line || leg.From != want[i].From || leg.To != want[i].To || !scheduleClock(leg.Departure) || !scheduleClock(leg.Arrival) || leg.Destination == "" {
					valid = false
					break
				}
			}
			if valid && p.Info.Departure == legs[0].Departure && p.Info.Arrival == legs[len(legs)-1].Arrival {
				paths = append(paths, commutePath{p.Info.Departure, p.Info.Arrival, legs})
			}
		}
	} else if !empty && *result.Notification != 2 && *result.Notification != 3 {
		fail()
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Transit-Data", "schedule")
	json.NewEncoder(w).Encode(struct {
		Paths []commutePath `json:"paths"`
	}{paths})
}
