package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func (e *env) rpc(body, ip string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:40000"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if ip != "" {
		r.Header.Set("X-Forwarded-For", ip)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

// callTool은 도구를 부르고 결과 글과 isError를 돌려준다.
func (e *env) callTool(name, args string) (string, bool) {
	e.t.Helper()
	w := e.rpc(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`, "")
	if w.Code != 200 {
		e.t.Fatalf("%s: %d %s", name, w.Code, w.Body)
	}
	var resp struct {
		ID     int
		Result struct {
			Content []struct{ Type, Text string }
			IsError bool
		}
		Error *rpcErr
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Error != nil || resp.ID != 7 || len(resp.Result.Content) != 1 {
		e.t.Fatalf("%s: %v %s", name, err, w.Body)
	}
	return resp.Result.Content[0].Text, resp.Result.IsError
}

func TestMCPProtocol(t *testing.T) {
	e := newEnv(t)
	w := e.rpc(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`, "")
	m := decode(t, w)
	res := m["result"].(map[string]any)
	if w.Code != 200 || res["protocolVersion"] != "2025-06-18" || res["capabilities"].(map[string]any)["tools"] == nil {
		t.Fatalf("initialize %d %s", w.Code, w.Body)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content-type %q", ct)
	}
	// 모르는 버전은 최신으로 답한다
	m = decode(t, e.rpc(`{"jsonrpc":"2.0","id":"a","method":"initialize","params":{"protocolVersion":"1999-01-01"}}`, ""))
	if m["result"].(map[string]any)["protocolVersion"] != mcpVersions[0] || m["id"] != "a" {
		t.Fatalf("version fallback %v", m)
	}
	// 알림은 본문 없이 202
	if w := e.rpc(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, ""); w.Code != 202 || w.Body.Len() != 0 {
		t.Fatalf("notification %d %s", w.Code, w.Body)
	}
	m = decode(t, e.rpc(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, ""))
	tools := m["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 3 || tools[1].(map[string]any)["inputSchema"].(map[string]any)["type"] != "object" {
		t.Fatalf("tools %v", tools)
	}
	m = decode(t, e.rpc(`{"jsonrpc":"2.0","id":3,"method":"ping"}`, ""))
	if m["result"] == nil || m["error"] != nil {
		t.Fatalf("ping %v", m)
	}
	m = decode(t, e.rpc(`{"jsonrpc":"2.0","id":4,"method":"resources/list"}`, ""))
	if m["error"].(map[string]any)["code"] != float64(rpcMethodNotFound) {
		t.Fatalf("unknown method %v", m)
	}
	m = decode(t, e.rpc(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"nope"}}`, ""))
	if m["error"].(map[string]any)["code"] != float64(rpcInvalidParams) {
		t.Fatalf("unknown tool %v", m)
	}
	m = decode(t, e.rpc(`{nope`, ""))
	if m["error"].(map[string]any)["code"] != float64(rpcParseError) {
		t.Fatalf("parse error %v", m)
	}
	// 배열: 알림은 빼고 요청에만 답한다
	w = e.rpc(`[{"jsonrpc":"2.0","method":"notifications/initialized"},{"jsonrpc":"2.0","id":9,"method":"ping"}]`, "")
	var batch []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &batch); err != nil || len(batch) != 1 || batch[0]["id"] != 9.0 {
		t.Fatalf("batch %s", w.Body)
	}
	if w := e.get("/mcp", ""); w.Code != 405 || w.Header().Get("Allow") != "POST" {
		t.Fatalf("GET %d", w.Code)
	}
}

func TestMCPSearch(t *testing.T) {
	e := newEnv(t)
	text, isErr := e.callTool("search_places", `{"query":"서교"}`)
	if isErr || !strings.Contains(text, `"region":"1144066000"`) || !strings.Contains(text, "서울특별시 마포구 서교동") {
		t.Fatalf("search %s", text)
	}
	// 중간 단계를 건너뛴 이름
	text, _ = e.callTool("search_places", `{"query":"서울 서교동","limit":3}`)
	if !strings.Contains(text, `"region":"1144066000"`) {
		t.Fatalf("skip-level search %s", text)
	}
	if text, isErr = e.callTool("search_places", `{"query":" "}`); !isErr {
		t.Fatalf("empty query %s", text)
	}
	if text, _ = e.callTool("search_places", `{"query":"없는곳없는곳"}`); text != `{"places":[]}` {
		t.Fatalf("no hit %s", text)
	}
}

func TestMCPWeather(t *testing.T) {
	e := newEnv(t)
	reg := regions.ForGrid(60, 127) // 수집 대상이 아닌 격자: 즉시 조회
	text, isErr := e.callTool("get_weather", `{"place":"`+reg.Full()+`","hours":6}`)
	if isErr {
		t.Fatalf("weather %s", text)
	}
	var out struct {
		Place   map[string]any
		Now     string
		Current *mcpHour
		Hourly  []mcpHour
		Daily   []mcpDay
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	if out.Place["region"] != reg.Code || out.Now != "2026-11-10 14:20" || out.Current == nil || out.Current.Tmp == nil {
		t.Fatalf("head %s", text)
	}
	if n := len(out.Hourly); n < 6 || n > 8 || out.Hourly[0].T != "2026-11-10 15:00" {
		t.Fatalf("hourly %d %+v", len(out.Hourly), out.Hourly)
	}
	if len(out.Daily) < 2 || out.Daily[1].Label != "오늘" || out.Daily[1].Sunrise == "" {
		t.Fatalf("daily %+v", out.Daily)
	}
	if strings.Contains(text, `"src"`) || strings.Contains(text, `"nx"`) {
		t.Fatalf("internal fields leaked: %s", text)
	}

	// 지난 기록 포함
	text, _ = e.callTool("get_weather", `{"region":"`+reg.Code+`","hours":1,"past_hours":3}`)
	if !strings.Contains(text, `"t":"2026-11-10 11:00"`) && !strings.Contains(text, `"t":"2026-11-10 12:00"`) {
		t.Fatalf("past %s", text)
	}
	// 좌표
	if text, isErr = e.callTool("get_weather", fmt.Sprintf(`{"lat":%f,"lon":%f,"hours":1}`, reg.Lat, reg.Lon)); isErr || !strings.Contains(text, `"hourly":[{`) {
		t.Fatalf("latlon %s", text)
	}
	for _, bad := range []string{`{}`, `{"lat":37.5}`, `{"lat":0,"lon":0}`, `{"region":"0000000000"}`, `{"place":"없는곳없는곳"}`, `{"hours":"x","place":"서교동"}`} {
		if text, isErr = e.callTool("get_weather", bad); !isErr {
			t.Fatalf("%s should fail: %s", bad, text)
		}
	}
}
