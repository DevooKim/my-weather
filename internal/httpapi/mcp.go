package httpapi

// MCP 서버(Model Context Protocol, Streamable HTTP). AI 클라이언트가 이 서버의 날씨를 도구로 읽는다.
//
//	POST /mcp   JSON-RPC 2.0 요청 하나(또는 배열). 응답은 application/json 한 번.
//
// 상태가 없다: 세션 ID를 주지 않고, 서버가 먼저 보내는 메시지(SSE)도 없어서 GET은 405다.
// OAuth 액세스 토큰(oauth.go)이 있어야 한다. 도구는 읽기만 한다. 요청 제한은 IP별이고,
// 처음 보는 격자는 타임라인과 같은 한도를 사용자별로 쓴다.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"myweather/internal/grid"
	"myweather/internal/kst"
	"myweather/internal/timeline"
)

// mcpVersions는 응답할 수 있는 프로토콜 버전이다(앞이 최신). 클라이언트가 이 중 하나를 요청하면
// 그대로, 아니면 최신으로 답한다. 도구 호출만 쓰므로 버전 사이 차이가 없다.
var mcpVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const (
	mcpDefaultHours = 24
	mcpMaxHours     = 120
	mcpMaxPastHours = 48
	mcpTimeFmt      = "2006-01-02 15:04"
)

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcErr         `json:"error,omitempty"`
}

const (
	rpcParseError     = -32700
	rpcInvalidRequest = -32600
	rpcMethodNotFound = -32601
	rpcInvalidParams  = -32602
)

func (s *Server) mcp(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	who, ok := s.mcpAuth(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "MCP는 POST로만 받아요.", 0)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{rpcParseError, "request body too large or unreadable"}})
		return
	}
	body = bytes.TrimSpace(body)
	if len(body) > 0 && body[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(body, &batch); err != nil || len(batch) == 0 || len(batch) > 20 {
			writeJSON(w, http.StatusBadRequest, rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{rpcInvalidRequest, "invalid batch"}})
			return
		}
		var out []rpcResp
		for _, raw := range batch {
			if resp := s.mcpMessage(r.Context(), raw, who); resp != nil {
				out = append(out, *resp)
			}
		}
		if len(out) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	resp := s.mcpMessage(r.Context(), body, who)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted) // 알림·응답 메시지: 본문 없음
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// mcpMessage는 메시지 하나를 처리한다. 응답이 필요 없는 메시지(알림, 클라이언트의 응답)는 nil.
func (s *Server) mcpMessage(ctx context.Context, raw []byte, who mcpCaller) *rpcResp {
	var req rpcReq
	if err := json.Unmarshal(raw, &req); err != nil {
		return &rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{rpcParseError, "invalid JSON"}}
	}
	if req.Method == "" || len(req.ID) == 0 {
		if req.Method == "" && len(req.ID) == 0 {
			return &rpcResp{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcErr{rpcInvalidRequest, "not a JSON-RPC message"}}
		}
		return nil
	}
	resp := &rpcResp{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		ver := mcpVersions[0]
		if slices.Contains(mcpVersions, p.ProtocolVersion) {
			ver = p.ProtocolVersion
		}
		resp.Result = map[string]any{
			"protocolVersion": ver,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "my-weather", "title": "my-weather (한국 날씨)", "version": s.o.Version},
			"instructions": "대한민국 날씨(기상청 단기예보·실황, 에어코리아 미세먼지). 장소 이름을 알면 get_weather에 place로 바로 넘기고, " +
				"같은 이름이 여러 곳이면 search_places로 고른 뒤 region 코드로 조회하세요. \"집\", \"회사\"처럼 사용자가 정한 이름은 " +
				"list_favorites에서 찾습니다. 시각은 모두 한국 시간(KST)입니다.",
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": mcpTools}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &rpcErr{rpcInvalidParams, "invalid params"}
			break
		}
		t0 := time.Now()
		var out any
		var terr error
		switch p.Name {
		case "search_places":
			out, terr = s.mcpSearch(p.Arguments)
		case "get_weather":
			out, terr = s.mcpWeather(ctx, p.Arguments, who.key)
		case "list_favorites":
			out, terr = s.mcpFavorites(ctx, who.uid)
		default:
			resp.Error = &rpcErr{rpcInvalidParams, "unknown tool: " + p.Name}
			return resp
		}
		// 인자(장소·위경도)는 로그에 남기지 않는다
		s.log.Info("mcp: tool", "name", p.Name, "ok", terr == nil, "ms", time.Since(t0).Milliseconds())
		resp.Result = toolResult(out, terr)
	default:
		resp.Error = &rpcErr{rpcMethodNotFound, "method not found: " + req.Method}
	}
	return resp
}

// toolResult: 도구 실패는 프로토콜 오류가 아니라 isError 결과로 돌려준다(모델이 읽고 고쳐 부를 수 있게).
func toolResult(out any, err error) map[string]any {
	if err != nil {
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": err.Error()}}, "isError": true}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if e := enc.Encode(out); e != nil {
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": "결과를 만들지 못했어요."}}, "isError": true}
	}
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": strings.TrimSpace(buf.String())}}}
}

type obj = map[string]any

var mcpReadOnly = obj{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": true}

var mcpTools = []obj{
	{
		"name":  "search_places",
		"title": "장소 찾기",
		"description": "대한민국 행정구역(시·도, 시·군·구, 읍·면·동)을 이름으로 찾습니다. " +
			"같은 이름이 여러 곳일 때 후보를 보고 고르는 데 씁니다. 결과의 region 코드를 get_weather에 넘기세요.",
		"inputSchema": obj{
			"type": "object",
			"properties": obj{
				"query": obj{"type": "string", "description": "장소 이름. 예: \"서교동\", \"분당구 정자동\", \"제주시\""},
				"limit": obj{"type": "integer", "minimum": 1, "maximum": 20, "description": "최대 개수 (기본 10)"},
			},
			"required": []string{"query"},
		},
		"annotations": mcpReadOnly,
	},
	{
		"name":  "get_weather",
		"title": "날씨 보기",
		"description": "대한민국 한 장소의 지금 날씨, 시간별 예보(최대 5일쯤), 일별 요약, 미세먼지·안개를 돌려줍니다. " +
			"어제 같은 시각과의 기온 차이와 곧 있을 변화(비 시작·그침, 영하, 큰 기온 변화)도 들어 있습니다. " +
			"장소는 place(이름), region(search_places의 코드), lat+lon 중 하나로 정합니다. 시각은 한국 시간(KST). " +
			"sky: clear 맑음, partly 구름많음, cloudy 흐림. precip_type: rain, rain_snow, snow, shower, drizzle, drizzle_snow, flurry. " +
			"hourly는 가까운 시간은 1시간, 먼 시간은 3시간 칸(span_h)입니다. 기온 °C, 바람 m/s, 강수 mm, 적설 cm.",
		"inputSchema": obj{
			"type": "object",
			"properties": obj{
				"place":      obj{"type": "string", "description": "장소 이름. 예: \"서교동\", \"성남시 정자동\". 가장 잘 맞는 한 곳을 고르고 다른 후보는 other_matches로 알려 줍니다."},
				"region":     obj{"type": "string", "description": "search_places가 준 행정구역 코드(10자리)"},
				"lat":        obj{"type": "number", "description": "위도 (lon과 함께)"},
				"lon":        obj{"type": "number", "description": "경도 (lat과 함께)"},
				"hours":      obj{"type": "integer", "minimum": 1, "maximum": mcpMaxHours, "description": "지금부터 몇 시간 뒤까지 시간별 예보를 넣을지 (기본 24)"},
				"past_hours": obj{"type": "integer", "minimum": 0, "maximum": mcpMaxPastHours, "description": "지금부터 몇 시간 전까지 지난 기록을 넣을지 (기본 0, 어제 00시까지만 있음)"},
			},
		},
		"annotations": mcpReadOnly,
	},
	{
		"name":  "list_favorites",
		"title": "내 즐겨찾기",
		"description": "사용자가 앱에 저장한 즐겨찾기 장소 목록입니다(\"집\", \"회사\" 같은 이름). " +
			"날씨는 region이 있으면 get_weather의 region으로, 없으면 lat·lon으로 조회하세요.",
		"inputSchema": obj{"type": "object", "properties": obj{}},
		"annotations": obj{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
	},
}

// --- list_favorites ---

func (s *Server) mcpFavorites(ctx context.Context, uid int64) (any, error) {
	if uid == 0 {
		return nil, fmt.Errorf("로그인한 연결에서만 즐겨찾기를 볼 수 있어요.")
	}
	favs, _, err := s.o.DB.Favorites(ctx, uid)
	if err != nil {
		s.log.Error("mcp: favorites", "err", err)
		return nil, fmt.Errorf("즐겨찾기를 읽지 못했어요.")
	}
	items := []obj{}
	for _, f := range favs {
		p := s.placeFor(f.NX, f.NY, s.o.Regions.ByCode(f.Region))
		it := obj{"name": f.Name, "lat": p.Lat, "lon": p.Lon}
		if p.Full != "" {
			it["full"] = p.Full
		}
		if f.Region != "" {
			it["region"] = f.Region
		}
		items = append(items, it)
	}
	return obj{"favorites": items}, nil
}

// --- search_places ---

type mcpPlace struct {
	Region string   `json:"region"`
	Name   string   `json:"name"`
	Full   string   `json:"full"`
	Lat    *float64 `json:"lat,omitempty"`
	Lon    *float64 `json:"lon,omitempty"`
}

func toMCPPlace(r *grid.Region) mcpPlace {
	p := mcpPlace{Region: r.Code, Name: r.Name(), Full: r.Full()}
	if r.HasPos {
		lat, lon := r.Lat, r.Lon
		p.Lat, p.Lon = &lat, &lon
	}
	return p
}

// findPlaces는 이름으로 찾는다. 붙여 쓴 전체 이름에 없으면("서울 서교동"처럼 중간 단계를 건너뛴 경우)
// 마지막 낱말로 찾은 뒤 나머지 낱말이 모두 들어 있는 곳만 남긴다.
func (s *Server) findPlaces(q string, limit int) []*grid.Region {
	if hits := s.o.Regions.Search(q, limit); len(hits) > 0 {
		return hits
	}
	words := strings.Fields(q)
	if len(words) < 2 {
		return nil
	}
	var out []*grid.Region
	for _, r := range s.o.Regions.Search(words[len(words)-1], 200) {
		full := grid.Normalize(r.Full())
		ok := true
		for _, w := range words[:len(words)-1] {
			if !strings.Contains(full, grid.Normalize(w)) {
				ok = false
				break
			}
		}
		if ok {
			if out = append(out, r); len(out) == limit {
				break
			}
		}
	}
	return out
}

func checkQuery(q string) (string, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return "", fmt.Errorf("장소 이름이 비어 있어요.")
	}
	if len([]rune(q)) > 50 {
		return "", fmt.Errorf("장소 이름이 너무 길어요 (50자까지).")
	}
	return q, nil
}

func (s *Server) mcpSearch(args json.RawMessage) (any, error) {
	var a struct {
		Query string   `json:"query"`
		Limit *float64 `json:"limit"`
	}
	if err := unmarshalArgs(args, &a); err != nil {
		return nil, err
	}
	q, err := checkQuery(a.Query)
	if err != nil {
		return nil, err
	}
	limit := 10
	if a.Limit != nil {
		limit = int(math.Max(1, math.Min(20, *a.Limit)))
	}
	places := []mcpPlace{}
	for _, r := range s.findPlaces(q, limit) {
		places = append(places, toMCPPlace(r))
	}
	return obj{"places": places}, nil
}

func unmarshalArgs(args json.RawMessage, v any) error {
	if len(bytes.TrimSpace(args)) == 0 {
		return nil
	}
	if err := json.Unmarshal(args, v); err != nil {
		return fmt.Errorf("인자 형식이 올바르지 않아요: %v", err)
	}
	return nil
}

// --- get_weather ---

type mcpHour struct {
	T          string   `json:"t"`
	SpanH      int      `json:"span_h,omitempty"` // 1시간 칸이면 생략
	Tmp        *float64 `json:"tmp,omitempty"`
	Feels      *float64 `json:"feels,omitempty"`
	Sky        string   `json:"sky,omitempty"`
	PrecipType string   `json:"precip_type,omitempty"`
	Precip     string   `json:"precip,omitempty"`
	Snow       string   `json:"snow,omitempty"`
	Pop        *int     `json:"pop,omitempty"`
	Humidity   *float64 `json:"humidity,omitempty"`
	Wind       *float64 `json:"wind_ms,omitempty"`
	WindDir    string   `json:"wind_dir,omitempty"`
	Lightning  bool     `json:"lightning,omitempty"`
}

type mcpDay struct {
	Date       string   `json:"date"`
	Label      string   `json:"label,omitempty"`
	Tmin       *float64 `json:"tmin,omitempty"`
	Tmax       *float64 `json:"tmax,omitempty"`
	Sky        string   `json:"sky,omitempty"`
	PrecipType string   `json:"precip_type,omitempty"`
	PopMax     *int     `json:"pop_max,omitempty"`
	Precip     string   `json:"precip,omitempty"`
	Sunrise    string   `json:"sunrise,omitempty"`
	Sunset     string   `json:"sunset,omitempty"`
}

type mcpEvent struct {
	Type       string   `json:"type"`
	At         string   `json:"at,omitempty"`
	PrecipType string   `json:"precip_type,omitempty"`
	Pop        *int     `json:"pop,omitempty"`
	Tmp        *float64 `json:"tmp,omitempty"`
	FromT      string   `json:"from_t,omitempty"`
	ToT        string   `json:"to_t,omitempty"`
	From       *float64 `json:"from,omitempty"`
	To         *float64 `json:"to,omitempty"`
	Delta      *float64 `json:"delta,omitempty"`
}

type mcpWeatherOut struct {
	Place        obj        `json:"place"`
	OtherMatches []mcpPlace `json:"other_matches,omitempty"`
	Timezone     string     `json:"timezone"`
	Now          string     `json:"now"`
	Current      *mcpHour   `json:"current,omitempty"`
	Summary      []string   `json:"summary,omitempty"`
	Yesterday    obj        `json:"yesterday_same_hour,omitempty"`
	Events       []mcpEvent `json:"events,omitempty"`
	Air          obj        `json:"air,omitempty"`
	Fog          obj        `json:"fog,omitempty"`
	Hourly       []mcpHour  `json:"hourly"`
	Daily        []mcpDay   `json:"daily"`
	Notes        []string   `json:"notes,omitempty"`
}

func fmtT(t time.Time) string { return t.In(kst.Loc).Format(mcpTimeFmt) }

func fmtTP(t *time.Time) string {
	if t == nil {
		return ""
	}
	return fmtT(*t)
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// precipType은 "none"을 빈 값으로 바꾼다(생략).
func precipType(p string) string {
	if p == "none" {
		return ""
	}
	return p
}

// amountText는 강수량·적설을 글로 돌려준다. 없음(0)은 빈 값.
func amountText(a *timeline.Amount, unit string) string {
	if a == nil || (a.MM == 0 && a.Min == 0 && (a.Max == nil || *a.Max == 0)) {
		return ""
	}
	if a.Text != "" {
		return a.Text
	}
	return fmt.Sprintf("%g%s", a.MM, unit)
}

func toMCPHour(sl timeline.Slot) mcpHour {
	h := mcpHour{
		T: fmtT(sl.T), Tmp: sl.Tmp, Feels: sl.Feels, Sky: str(sl.Sky), PrecipType: precipType(str(sl.Pty)),
		Precip: amountText(sl.Pcp, "mm"), Snow: amountText(sl.Sno, "cm"), Pop: sl.Pop,
		Humidity: sl.Reh, Wind: sl.Wsd, WindDir: str(sl.Dir16), Lightning: sl.Lgt != nil && *sl.Lgt > 0,
	}
	if sl.H > 1 {
		h.SpanH = sl.H
	}
	return h
}

// mcpPlaceOf는 인자로 장소를 정한다. 이름으로 찾았으면 다른 후보도 돌려준다.
func (s *Server) mcpPlaceOf(place, region string, lat, lon *float64) (timeline.Place, []mcpPlace, error) {
	var none timeline.Place
	place, region = strings.TrimSpace(place), strings.TrimSpace(region)
	switch {
	case region != "":
		reg := s.o.Regions.ByCode(region)
		if reg == nil {
			return none, nil, fmt.Errorf("없는 행정구역 코드예요: %q. search_places로 코드를 찾아 주세요.", region)
		}
		return s.placeFor(reg.NX, reg.NY, reg), nil, nil
	case lat != nil || lon != nil:
		if lat == nil || lon == nil || math.IsNaN(*lat) || math.IsNaN(*lon) {
			return none, nil, fmt.Errorf("lat과 lon을 함께 넣어 주세요.")
		}
		nx, ny, ok := grid.ToGrid(*lat, *lon)
		if !ok {
			return none, nil, fmt.Errorf("대한민국 예보 구역 밖의 좌표예요.")
		}
		reg, _ := s.o.Regions.NearestInGrid(nx, ny, *lat, *lon)
		return s.placeFor(nx, ny, reg), nil, nil
	case place != "":
		q, err := checkQuery(place)
		if err != nil {
			return none, nil, err
		}
		hits := s.findPlaces(q, 6)
		if len(hits) == 0 {
			return none, nil, fmt.Errorf("%q에 맞는 장소를 찾지 못했어요. 읍·면·동이나 시·군·구 이름으로 다시 시도해 주세요.", q)
		}
		var others []mcpPlace
		for _, r := range hits[1:] {
			others = append(others, toMCPPlace(r))
		}
		return s.placeFor(hits[0].NX, hits[0].NY, hits[0]), others, nil
	}
	return none, nil, fmt.Errorf("place, region, lat+lon 중 하나가 필요해요.")
}

func (s *Server) mcpWeather(ctx context.Context, args json.RawMessage, key string) (any, error) {
	var a struct {
		Place     string   `json:"place"`
		Region    string   `json:"region"`
		Lat       *float64 `json:"lat"`
		Lon       *float64 `json:"lon"`
		Hours     *float64 `json:"hours"`
		PastHours *float64 `json:"past_hours"`
	}
	if err := unmarshalArgs(args, &a); err != nil {
		return nil, err
	}
	hours, past := mcpDefaultHours, 0
	if a.Hours != nil {
		hours = int(math.Max(1, math.Min(mcpMaxHours, *a.Hours)))
	}
	if a.PastHours != nil {
		past = int(math.Max(0, math.Min(mcpMaxPastHours, *a.PastHours)))
	}
	place, others, err := s.mcpPlaceOf(a.Place, a.Region, a.Lat, a.Lon)
	if err != nil {
		return nil, err
	}
	tl, _, ae := s.loadTimeline(ctx, place, key)
	if ae != nil {
		msg := ae.msg
		if ae.retry > 0 {
			msg += fmt.Sprintf(" (%d초 뒤)", int(math.Ceil(ae.retry.Seconds())))
		}
		return nil, fmt.Errorf("%s", msg)
	}

	out := mcpWeatherOut{
		Place:        obj{"name": tl.Place.Name, "full": tl.Place.Full, "region": tl.Place.Region, "lat": tl.Place.Lat, "lon": tl.Place.Lon},
		OtherMatches: others,
		Timezone:     "Asia/Seoul",
		Now:          fmtT(tl.Now),
		Summary:      tl.Summary.Text,
		Hourly:       []mcpHour{},
		Daily:        []mcpDay{},
	}
	nowHour := tl.Now.In(kst.Loc).Truncate(time.Hour)
	from, to := nowHour.Add(-time.Duration(past)*time.Hour), nowHour.Add(time.Duration(hours)*time.Hour)
	for _, sl := range tl.Slots {
		if sl.Phase == "now" {
			h := toMCPHour(sl)
			out.Current = &h
			continue
		}
		// 칸이 범위와 겹치면 넣는다(3시간 칸은 시작 시각 기준으로 잘리지 않게)
		end := sl.T.Add(time.Duration(max(sl.H, 1)) * time.Hour)
		if end.After(from) && !sl.T.After(to) {
			out.Hourly = append(out.Hourly, toMCPHour(sl))
		}
	}
	if y := tl.Summary.Yesterday; y != nil && y.Tmp != nil {
		out.Yesterday = obj{"t": fmtT(y.T), "tmp": *y.Tmp}
		if tl.Summary.DiffTmp != nil {
			out.Yesterday["diff_tmp"] = *tl.Summary.DiffTmp // 지금 - 어제
		}
	}
	for _, e := range tl.Summary.Events {
		out.Events = append(out.Events, mcpEvent{
			Type: e.Type, At: fmtTP(e.At), PrecipType: precipType(str(e.Pty)), Pop: e.Pop, Tmp: e.Tmp,
			FromT: fmtTP(e.FromT), ToT: fmtTP(e.ToT), From: e.From, To: e.To, Delta: e.Delta,
		})
	}
	if a := tl.Air; a != nil {
		out.Air = obj{"station": a.Station, "at": fmtT(a.At), "grade": a.Text}
		if a.PM10 != nil {
			out.Air["pm10"] = *a.PM10
		}
		if a.PM25 != nil {
			out.Air["pm25"] = *a.PM25
		}
	}
	if f := tl.Fog; f != nil {
		out.Fog = obj{"fog": f.Fog, "visibility_m": f.Vis, "at": fmtT(f.At)}
	}
	for _, d := range tl.Daily {
		md := mcpDay{
			Date: d.Date, Label: d.Label, Tmin: d.Tmin, Tmax: d.Tmax, Sky: str(d.Sky),
			PrecipType: precipType(d.Pty), PopMax: d.PopMax, Precip: amountText(d.Pcp, "mm"),
		}
		if d.Sun != nil {
			md.Sunrise, md.Sunset = d.Sun.Rise.In(kst.Loc).Format("15:04"), d.Sun.Set.In(kst.Loc).Format("15:04")
		}
		out.Daily = append(out.Daily, md)
	}
	if !tl.Complete {
		out.Notes = append(out.Notes, "지난 기록 일부를 아직 받는 중이에요. 예보는 그대로 쓸 수 있어요.")
	}
	return out, nil
}
