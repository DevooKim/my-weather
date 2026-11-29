package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const tagoBase = "https://apis.data.go.kr/1613000"

type tagoString string

func (s *tagoString) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*s = ""
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*s = tagoString(v)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*s = tagoString(n.String())
	return nil
}

type tagoItem struct {
	ID        string     `json:"nodeid"`
	Name      string     `json:"nodenm"`
	Number    tagoString `json:"nodeno"`
	City      tagoString `json:"citycode"`
	Route     tagoString `json:"routeno"`
	Seconds   tagoString `json:"arrtime"`
	Remaining tagoString `json:"arrprevstationcnt"`
}

type transitStop struct {
	ID       string `json:"id"`
	CityCode int    `json:"cityCode"`
	Name     string `json:"name"`
	Number   string `json:"number"`
}

type transitArrival struct {
	Route          string `json:"route"`
	Seconds        int    `json:"seconds"`
	RemainingStops int    `json:"remainingStops"`
}

// tagoList reads every page; an upstream failure must not look like an empty result.
func (s *Server) tagoList(ctx context.Context, operation string, q url.Values) ([]tagoItem, error) {
	base := s.o.TransitBaseURL
	if base == "" {
		base = tagoBase
	}
	client := &http.Client{Timeout: 8 * time.Second}
	q.Set("_type", "json")
	q.Set("numOfRows", "100")
	var all []tagoItem
	for page := 1; page <= 100; page++ {
		q.Set("pageNo", strconv.Itoa(page))
		u := strings.TrimRight(base, "/") + "/" + operation + "?" + q.Encode() + "&serviceKey=" + s.o.TransitKey
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, errors.New("invalid upstream request")
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, errors.New("upstream request failed")
		}
		data, readErr := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		res.Body.Close()
		if readErr != nil || res.StatusCode != http.StatusOK {
			return nil, errors.New("upstream response failed")
		}
		var env struct {
			Response struct {
				Header struct {
					Code string `json:"resultCode"`
				} `json:"header"`
				Body struct {
					Total tagoString      `json:"totalCount"`
					Items json.RawMessage `json:"items"`
				} `json:"body"`
			} `json:"response"`
		}
		if json.Unmarshal(data, &env) != nil || env.Response.Header.Code != "00" {
			return nil, errors.New("invalid upstream response")
		}
		total, err := strconv.Atoi(string(env.Response.Body.Total))
		if err != nil || total < 0 {
			return nil, errors.New("invalid upstream total")
		}
		if total == 0 {
			return all, nil
		}
		var items struct {
			Item json.RawMessage `json:"item"`
		}
		if json.Unmarshal(env.Response.Body.Items, &items) != nil || len(items.Item) == 0 || string(items.Item) == "null" {
			return nil, errors.New("missing upstream items")
		}
		var list []tagoItem
		if items.Item[0] == '[' {
			if json.Unmarshal(items.Item, &list) != nil {
				return nil, errors.New("invalid upstream items")
			}
		} else {
			var item tagoItem
			if json.Unmarshal(items.Item, &item) != nil {
				return nil, errors.New("invalid upstream item")
			}
			list = []tagoItem{item}
		}
		if len(list) == 0 {
			return nil, errors.New("missing upstream items")
		}
		all = append(all, list...)
		if len(all) >= total {
			return all, nil
		}
	}
	return nil, errors.New("too many upstream pages")
}

func (s *Server) transitStops(w http.ResponseWriter, r *http.Request) {
	if s.o.TransitKey == "" {
		writeErr(w, 503, "unavailable", "버스 정보가 설정되지 않았어요.", 0)
		return
	}
	v := r.URL.Query()
	q := url.Values{}
	op := "BusSttnInfoInqireService/getCrdntPrxmtSttnList"
	city := 0
	name := strings.TrimSpace(v.Get("name"))
	if name == "" {
		name = strings.TrimSpace(v.Get("number"))
	}
	if name != "" || v.Has("cityCode") {
		var err error
		city, err = strconv.Atoi(v.Get("cityCode"))
		if err != nil || city <= 0 || city > 99999 || name == "" || utf8.RuneCountInString(name) > 30 {
			writeErr(w, 400, "invalid_request", "도시코드와 정류소명 또는 번호가 필요해요.", 0)
			return
		}
		op = "BusSttnInfoInqireService/getSttnNoList"
		q.Set("cityCode", strconv.Itoa(city))
		if strings.IndexFunc(name, func(r rune) bool { return !unicode.IsDigit(r) }) < 0 {
			q.Set("nodeNo", name)
		} else {
			q.Set("nodeNm", name)
		}
	} else {
		lat, e1 := strconv.ParseFloat(v.Get("lat"), 64)
		lon, e2 := strconv.ParseFloat(v.Get("lon"), 64)
		if e1 != nil || e2 != nil || math.IsNaN(lat) || math.IsNaN(lon) || math.IsInf(lat, 0) || math.IsInf(lon, 0) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			writeErr(w, 400, "invalid_request", "올바른 위도와 경도가 필요해요.", 0)
			return
		}
		q.Set("gpsLati", v.Get("lat"))
		q.Set("gpsLong", v.Get("lon"))
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	items, err := s.tagoList(ctx, op, q)
	if err != nil {
		writeErr(w, 502, "upstream_error", "버스 정보를 가져오지 못했어요.", 0)
		return
	}
	stops := make([]transitStop, 0, len(items))
	for _, item := range items {
		c := city
		if item.City != "" {
			c, err = strconv.Atoi(string(item.City))
		}
		if err != nil || c <= 0 || item.ID == "" || item.Name == "" {
			writeErr(w, 502, "upstream_error", "버스 정보를 가져오지 못했어요.", 0)
			return
		}
		number := string(item.Number)
		if q.Get("nodeNo") != "" {
			if number == "" {
				number = name
			}
			if n, e := strconv.Atoi(number); e == nil {
				if searched, e := strconv.Atoi(name); e == nil && n == searched {
					number = name
				}
			}
		}
		stops = append(stops, transitStop{ID: item.ID, CityCode: c, Name: item.Name, Number: number})
	}
	writeJSON(w, 200, map[string]any{"stops": stops})
}

func (s *Server) transitArrivals(w http.ResponseWriter, r *http.Request) {
	if s.o.TransitKey == "" {
		writeErr(w, 503, "unavailable", "버스 정보가 설정되지 않았어요.", 0)
		return
	}
	v := r.URL.Query()
	city, err := strconv.Atoi(v.Get("cityCode"))
	node := strings.TrimSpace(v.Get("nodeId"))
	if err != nil || city <= 0 || city > 99999 || node == "" || utf8.RuneCountInString(node) > 30 {
		writeErr(w, 400, "invalid_request", "도시코드와 정류소 ID가 필요해요.", 0)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	items, err := s.tagoList(ctx, "ArvlInfoInqireService/getSttnAcctoArvlPrearngeInfoList", url.Values{"cityCode": {strconv.Itoa(city)}, "nodeId": {node}})
	if err != nil {
		writeErr(w, 502, "upstream_error", "버스 정보를 가져오지 못했어요.", 0)
		return
	}
	arrivals := make([]transitArrival, 0, len(items))
	for _, item := range items {
		seconds, e1 := strconv.Atoi(string(item.Seconds))
		remaining, e2 := strconv.Atoi(string(item.Remaining))
		if e1 != nil || e2 != nil || seconds < 0 || remaining < 0 || item.Route == "" {
			writeErr(w, 502, "upstream_error", "버스 정보를 가져오지 못했어요.", 0)
			return
		}
		arrivals = append(arrivals, transitArrival{Route: string(item.Route), Seconds: seconds, RemainingStops: remaining})
	}
	writeJSON(w, 200, map[string]any{"arrivals": arrivals})
}
