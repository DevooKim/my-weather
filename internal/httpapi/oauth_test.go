package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"myweather/internal/store"
)

const (
	testRedirect = "https://claude.ai/api/mcp/auth_callback"
	testVerifier = "verifier-verifier-verifier-verifier-verifier-123"
)

func pkceOf(v string) string {
	h := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// form은 바깥 클라이언트(브라우저 아님, Origin 없음)의 폼 요청이다.
func (a *adminEnv) form(path string, v url.Values) *httptest.ResponseRecorder {
	return a.do("POST", path, v.Encode(), false, "Origin", "", "Content-Type", "application/x-www-form-urlencoded")
}

func (a *adminEnv) registerClient(t *testing.T, redirect string) string {
	t.Helper()
	w := a.do("POST", "/oauth/register", `{"client_name":"Claude","redirect_uris":["`+redirect+`"]}`, false, "Origin", "")
	if w.Code != 201 {
		t.Fatalf("register %d %s", w.Code, w.Body)
	}
	return decode(t, w)["client_id"].(string)
}

func authzBody(clientID, redirect string, approve bool) string {
	b, _ := json.Marshal(authzReq{
		ClientID: clientID, RedirectURI: redirect, ResponseType: "code", CodeChallenge: pkceOf(testVerifier),
		CodeChallengeMethod: "S256", State: "st 1", Resource: origin + "/mcp", Approve: approve,
	})
	return string(b)
}

// approve는 동의하고 인가 코드를 돌려준다.
func (a *adminEnv) approve(t *testing.T, clientID, redirect string) string {
	t.Helper()
	w := a.do("POST", "/api/oauth/authorize", authzBody(clientID, redirect, true), true)
	if w.Code != 200 {
		t.Fatalf("approve %d %s", w.Code, w.Body)
	}
	u, err := url.Parse(decode(t, w)["redirect"].(string))
	if err != nil || u.Query().Get("state") != "st 1" || u.Query().Get("code") == "" || !strings.HasPrefix(u.String(), redirect+"?") {
		t.Fatalf("redirect %v", u)
	}
	return u.Query().Get("code")
}

func tokenForm(clientID, code string) url.Values {
	return url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {code},
		"redirect_uri": {testRedirect}, "code_verifier": {testVerifier}, "resource": {origin + "/mcp"}}
}

func (a *adminEnv) mcpCall(token, body string) *httptest.ResponseRecorder {
	hdr := []string{"Origin", "", "Content-Type", "application/json"}
	if token != "" {
		hdr = append(hdr, "Authorization", "Bearer "+token)
	}
	return a.do("POST", "/mcp", body, false, hdr...)
}

func TestOAuthFlow(t *testing.T) {
	a := newAdminEnv(t, false)

	// 토큰 없이 /mcp: 401 + 메타데이터 위치
	w := a.mcpCall("", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if w.Code != 401 || !strings.Contains(w.Header().Get("WWW-Authenticate"), `resource_metadata="`+origin+`/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("no token: %d %q", w.Code, w.Header().Get("WWW-Authenticate"))
	}
	if w := a.do("GET", "/mcp", "", false); w.Code != 401 {
		t.Fatalf("GET without token: %d", w.Code)
	}
	if w := a.mcpCall("mwa_nope", `{"jsonrpc":"2.0","id":1,"method":"ping"}`); w.Code != 401 || !strings.Contains(w.Header().Get("WWW-Authenticate"), "invalid_token") {
		t.Fatalf("bad token: %d", w.Code)
	}

	// 메타데이터
	for _, p := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp"} {
		m := decode(t, a.do("GET", p, "", false))
		if m["resource"] != origin+"/mcp" || m["authorization_servers"].([]any)[0] != origin {
			t.Fatalf("%s: %v", p, m)
		}
	}
	m := decode(t, a.do("GET", "/.well-known/oauth-authorization-server", "", false))
	if m["issuer"] != origin || m["token_endpoint"] != origin+"/oauth/token" || m["registration_endpoint"] != origin+"/oauth/register" ||
		m["code_challenge_methods_supported"].([]any)[0] != "S256" {
		t.Fatalf("server meta %v", m)
	}
	if w := a.do("GET", "/.well-known/openid-configuration", "", false); w.Code != 404 {
		t.Fatalf("unknown well-known: %d", w.Code)
	}

	// 등록
	for _, bad := range []string{`{}`, `{"redirect_uris":["http://evil.example/cb"]}`, `{"redirect_uris":["javascript:alert(1)"]}`, `{"redirect_uris":["https://a.example/cb#x"]}`} {
		if w := a.do("POST", "/oauth/register", bad, false, "Origin", "", "X-Forwarded-For", "203.0.113.50"); w.Code != 400 {
			t.Fatalf("register %s: %d", bad, w.Code)
		}
	}
	cid := a.registerClient(t, testRedirect)

	// 동의 화면 정보
	q := url.Values{"client_id": {cid}, "redirect_uri": {testRedirect}, "response_type": {"code"},
		"code_challenge": {pkceOf(testVerifier)}, "code_challenge_method": {"S256"}, "state": {"st 1"}, "resource": {origin + "/mcp"}}
	m = decode(t, a.do("GET", "/api/oauth/authorize?"+q.Encode(), "", false))
	if m["client_name"] != "Claude" || m["redirect_host"] != "claude.ai" || m["signed_in"] != false {
		t.Fatalf("info %v", m)
	}
	if m = decode(t, a.do("GET", "/api/oauth/authorize?"+q.Encode(), "", true)); m["signed_in"] != true {
		t.Fatalf("info signed in %v", m)
	}
	for k, v := range map[string]string{"redirect_uri": "https://evil.example/cb", "client_id": "mwc_none", "code_challenge_method": "plain",
		"response_type": "token", "resource": "https://other.example/mcp"} {
		q2 := url.Values{}
		for kk, vv := range q {
			q2[kk] = vv
		}
		q2.Set(k, v)
		if w := a.do("GET", "/api/oauth/authorize?"+q2.Encode(), "", true); w.Code != 400 {
			t.Fatalf("info with bad %s: %d", k, w.Code)
		}
	}
	if w := a.do("GET", "/oauth/authorize?"+q.Encode(), "", false); w.Code != 200 || w.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("page %d", w.Code)
	}

	// 허용은 로그인 + 같은 Origin이어야 한다
	if w := a.do("POST", "/api/oauth/authorize", authzBody(cid, testRedirect, true), false); w.Code != 401 {
		t.Fatalf("approve without login: %d", w.Code)
	}
	if w := a.do("POST", "/api/oauth/authorize", authzBody(cid, testRedirect, true), true, "Origin", "https://evil.example"); w.Code != 403 {
		t.Fatalf("approve cross-origin: %d", w.Code)
	}
	if w := a.do("POST", "/api/oauth/authorize", authzBody(cid, "https://evil.example/cb", true), true); w.Code != 400 {
		t.Fatalf("approve bad redirect: %d", w.Code)
	}
	w = a.do("POST", "/api/oauth/authorize", authzBody(cid, testRedirect, false), true)
	if r := decode(t, w)["redirect"].(string); !strings.Contains(r, "error=access_denied") || strings.Contains(r, "code=") {
		t.Fatalf("deny %s", r)
	}

	// 코드 → 토큰: 틀린 verifier는 실패하고 코드도 소멸
	code := a.approve(t, cid, testRedirect)
	f := tokenForm(cid, code)
	f.Set("code_verifier", "wrong-wrong-wrong-wrong-wrong-wrong-wrong-wrong")
	if w := a.form("/oauth/token", f); w.Code != 400 || decode(t, w)["error"] != "invalid_grant" {
		t.Fatalf("bad verifier: %d %s", w.Code, w.Body)
	}
	if w := a.form("/oauth/token", tokenForm(cid, code)); w.Code != 400 {
		t.Fatalf("code reuse after failure: %d", w.Code)
	}
	code = a.approve(t, cid, testRedirect)
	other := a.registerClient(t, testRedirect)
	if w := a.form("/oauth/token", tokenForm(other, code)); w.Code != 400 {
		t.Fatalf("other client: %d", w.Code)
	}
	code = a.approve(t, cid, testRedirect)
	w = a.form("/oauth/token", tokenForm(cid, code))
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("token %d %s", w.Code, w.Body)
	}
	tok := decode(t, w)
	access, refresh := tok["access_token"].(string), tok["refresh_token"].(string)
	if tok["token_type"] != "Bearer" || tok["expires_in"] != 3600.0 || !strings.HasPrefix(access, "mwa_") {
		t.Fatalf("token %v", tok)
	}
	if w := a.form("/oauth/token", tokenForm(cid, code)); w.Code != 400 {
		t.Fatalf("code reuse: %d", w.Code)
	}
	// DB에는 해시만
	var n int
	a.db.R.QueryRow(`SELECT count(*) FROM oauth_grant WHERE access_hash=? OR refresh_hash=?`, []byte(access), []byte(refresh)).Scan(&n)
	if n != 0 {
		t.Fatal("raw token stored")
	}

	// 토큰으로 /mcp
	if w := a.mcpCall(access, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); w.Code != 200 || !strings.Contains(w.Body.String(), "list_favorites") {
		t.Fatalf("mcp with token: %d %s", w.Code, w.Body)
	}
	if w := a.mcpCall(refresh, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); w.Code != 401 {
		t.Fatalf("refresh token as access: %d", w.Code)
	}
	// 즐겨찾기 도구는 토큰 주인의 목록
	if w := a.do("POST", "/api/favorites", `{"name":"집","region":"1144066000","nx":59,"ny":126}`, true); w.Code != 201 && w.Code != 200 {
		t.Fatalf("add favorite %d %s", w.Code, w.Body)
	}
	w = a.mcpCall(access, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_favorites","arguments":{}}}`)
	if !strings.Contains(w.Body.String(), `\"name\":\"집\"`) || !strings.Contains(w.Body.String(), `1144066000`) {
		t.Fatalf("favorites %s", w.Body)
	}

	// 액세스 토큰 만료 → 리프레시(한 번만 쓸 수 있음)
	a.now = a.now.Add(61 * time.Minute)
	if w := a.mcpCall(access, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); w.Code != 401 {
		t.Fatalf("expired access: %d", w.Code)
	}
	rf := url.Values{"grant_type": {"refresh_token"}, "client_id": {cid}, "refresh_token": {refresh}}
	rf2 := url.Values{"grant_type": {"refresh_token"}, "client_id": {other}, "refresh_token": {refresh}}
	if w := a.form("/oauth/token", rf2); w.Code != 400 {
		t.Fatalf("refresh by other client: %d", w.Code)
	}
	w = a.form("/oauth/token", rf)
	if w.Code != 200 {
		t.Fatalf("refresh %d %s", w.Code, w.Body)
	}
	access2 := decode(t, w)["access_token"].(string)
	if w := a.form("/oauth/token", rf); w.Code != 400 {
		t.Fatalf("refresh reuse: %d", w.Code)
	}
	if w := a.mcpCall(access2, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); w.Code != 200 {
		t.Fatalf("new access: %d", w.Code)
	}
	if w := a.form("/oauth/token", url.Values{"grant_type": {"password"}, "client_id": {cid}}); decode(t, w)["error"] != "unsupported_grant_type" {
		t.Fatalf("grant type %s", w.Body)
	}

	// 내 연결 목록과 끊기
	m = decode(t, a.do("GET", "/api/oauth/grants", "", true))
	items := m["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["name"] != "Claude" {
		t.Fatalf("grants %v", m)
	}
	id := int64(items[0].(map[string]any)["id"].(float64))
	// 다른 사용자는 못 끊는다
	u2, _ := a.db.CreateUser(t.Context(), store.RoleMember, a.now)
	if err := a.db.DeleteOAuthGrant(t.Context(), u2.ID, id); err != store.ErrNotFound {
		t.Fatalf("other user delete: %v", err)
	}
	if w := a.do("DELETE", "/api/oauth/grants/1", "", false); w.Code != 401 {
		t.Fatalf("delete without login: %d", w.Code)
	}
	if w := a.do("DELETE", "/api/oauth/grants/"+strconv.FormatInt(id, 10), "", true); w.Code != 204 {
		t.Fatalf("delete %d %s", w.Code, w.Body)
	}
	if w := a.mcpCall(access2, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); w.Code != 401 {
		t.Fatalf("revoked access: %d", w.Code)
	}

	// 정리: 연결 없는 오래된 클라이언트는 지운다
	if _, c, err := a.db.CleanupOAuth(t.Context(), a.now.Add(8*24*time.Hour)); err != nil || c != 2 {
		t.Fatalf("cleanup clients=%d err=%v", c, err)
	}
}

func TestOAuthLoopbackRedirect(t *testing.T) {
	a := newAdminEnv(t, false)
	cid := a.registerClient(t, "http://localhost:3118/callback")
	// loopback은 포트가 달라도 된다
	w := a.do("POST", "/api/oauth/authorize", authzBody(cid, "http://localhost:51234/callback", true), true)
	if w.Code != 200 || !strings.HasPrefix(decode(t, w)["redirect"].(string), "http://localhost:51234/callback?code=") {
		t.Fatalf("loopback %d %s", w.Code, w.Body)
	}
	if w := a.do("POST", "/api/oauth/authorize", authzBody(cid, "http://localhost:51234/other", true), true); w.Code != 400 {
		t.Fatalf("loopback other path: %d", w.Code)
	}
}

// 인증 설정이 없으면 OAuth는 없고, /mcp는 서버 안 요청만 받는다.
func TestMCPWithoutAuthConfig(t *testing.T) {
	e := newEnv(t)
	if w := e.rpc(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, "203.0.113.9"); w.Code != 503 {
		t.Fatalf("outside: %d", w.Code)
	}
	if w := e.rpc(`{"jsonrpc":"2.0","id":1,"method":"ping"}`, ""); w.Code != 200 {
		t.Fatalf("local: %d", w.Code)
	}
	if w := e.get("/.well-known/oauth-authorization-server", "203.0.113.9"); w.Code != 404 {
		t.Fatalf("meta: %d", w.Code)
	}
	if text, isErr := e.callTool("list_favorites", `{}`); !isErr {
		t.Fatalf("favorites without user: %s", text)
	}
}
