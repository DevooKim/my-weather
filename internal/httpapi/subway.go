package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

var subwayHTTP = &http.Client{Timeout: 8 * time.Second}

func (s *Server) subwayArrivals(w http.ResponseWriter, r *http.Request) {
	station := strings.TrimSpace(r.URL.Query().Get("station"))
	line := r.URL.Query().Get("line")
	if station == "" || utf8.RuneCountInString(station) > 30 || strings.ContainsAny(station, "/\\") || (line != "1" && line != "7") {
		writeErr(w, http.StatusBadRequest, "invalid_request", "역과 호선을 확인해 주세요.", 0)
		return
	}
	key := os.Getenv("SEOUL_SUBWAY_KEY")
	if key == "" {
		writeErr(w, http.StatusServiceUnavailable, "unavailable", "지하철 API 키가 설정되지 않았어요.", 0)
		return
	}
	// Seoul's documented endpoint is HTTP; the API key is visible to the network path.
	endpoint := fmt.Sprintf("http://swopenapi.seoul.go.kr/api/subway/%s/json/realtimeStationArrival/0/99/%s", url.PathEscape(key), url.PathEscape(station))
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint, nil)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "upstream_error", "지하철 정보를 가져오지 못했어요.", 0)
		return
	}
	resp, err := subwayHTTP.Do(req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "upstream_error", "지하철 정보를 가져오지 못했어요.", 0)
		return
	}
	defer resp.Body.Close()
	var data struct {
		ErrorMessage struct {
			Status int `json:"status"`
		} `json:"errorMessage"`
		Arrivals []struct {
			SubwayID    string `json:"subwayId"`
			Direction   string `json:"updnLine"`
			Destination string `json:"bstatnNm"`
			Message     string `json:"arvlMsg2"`
			Detail      string `json:"arvlMsg3"`
		} `json:"realtimeArrivalList"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(http.MaxBytesReader(w, resp.Body, 1<<20)).Decode(&data) != nil || data.ErrorMessage.Status != 200 {
		writeErr(w, http.StatusBadGateway, "upstream_error", "지하철 정보를 가져오지 못했어요.", 0)
		return
	}
	type arrival struct {
		Direction   string `json:"direction"`
		Destination string `json:"destination"`
		Message     string `json:"message"`
		Detail      string `json:"detail"`
	}
	arrivals := make([]arrival, 0)
	for _, a := range data.Arrivals {
		if a.SubwayID == "100"+line {
			arrivals = append(arrivals, arrival{a.Direction, a.Destination, a.Message, a.Detail})
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{"arrivals": arrivals})
}
