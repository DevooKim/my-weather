package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"myweather/internal/grid"
)

func (s *Server) kakaoPlaces(ctx context.Context, q string, limit int) ([]regionJSON, error) {
	params := url.Values{"query": {q}, "size": {strconv.Itoa(limit)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://dapi.kakao.com/v2/local/search/keyword.json?"+params.Encode(), nil)
	if err != nil {
		return nil, errors.New("could not build request")
	}
	req.Header.Set("Authorization", "KakaoAK "+s.o.KakaoRESTKey)
	res, err := s.kakaoHTTP.Do(req)
	if err != nil {
		// The transport error contains the URL and the user's search term.
		return nil, errors.New("request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	var data struct {
		Documents []struct {
			ID   string `json:"id"`
			Name string `json:"place_name"`
			Road string `json:"road_address_name"`
			Addr string `json:"address_name"`
			Lon  string `json:"x"`
			Lat  string `json:"y"`
		} `json:"documents"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&data); err != nil || data.Documents == nil {
		return nil, errors.New("invalid response")
	}
	var places []regionJSON
	for _, d := range data.Documents {
		name := strings.TrimSpace(d.Name)
		lat, latOK := parseCoord(d.Lat, -90, 90)
		lon, lonOK := parseCoord(d.Lon, -180, 180)
		if d.ID == "" || name == "" || !latOK || !lonOK {
			continue
		}
		nx, ny, ok := grid.ToGrid(lat, lon)
		if !ok {
			continue
		}
		addr := strings.TrimSpace(d.Road)
		if addr == "" {
			addr = strings.TrimSpace(d.Addr)
		}
		places = append(places, regionJSON{PlaceID: d.ID, Name: name, Full: addr, NX: nx, NY: ny, Lat: &lat, Lon: &lon})
		if len(places) == limit {
			break
		}
	}
	return places, nil
}
