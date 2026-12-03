package httpapi

// MCP용 OAuth 2.1 인가 서버(공개 클라이언트 + PKCE). /mcp는 여기서 준 액세스 토큰이 있어야 한다.
//
//	GET  /.well-known/oauth-protected-resource[/mcp]  보호 자원 메타데이터 (RFC 9728)
//	GET  /.well-known/oauth-authorization-server      인가 서버 메타데이터 (RFC 8414)
//	POST /oauth/register                              동적 클라이언트 등록 (RFC 7591)
//	GET  /oauth/authorize                             동의 화면 (웹 앱이 그린다)
//	GET  /api/oauth/authorize                         동의 화면에 보여 줄 요청 정보
//	POST /api/oauth/authorize                         허용·거절 (로그인 필요) → 돌아갈 주소
//	POST /oauth/token                                 인가 코드·리프레시 토큰 → 토큰
//	GET  /api/oauth/grants, DELETE /api/oauth/grants/{id}  내 연결 목록·끊기
//
// 로그인은 기존 패스키 세션을 쓴다. 인가 코드는 메모리에 2분, 한 번만 쓴다. 액세스 토큰 1시간,
// 리프레시 토큰은 쓸 때마다 바꾸고 마지막으로 쓴 뒤 90일. DB에는 토큰의 SHA-256만 둔다.
// 인증 설정(MYWEATHER_RP_ID)이 없으면 OAuth는 꺼지고 /mcp는 서버 안에서 온 요청만 받는다.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"myweather/internal/ratelimit"
	"myweather/internal/store"
)

const (
	oauthCodeTTL     = 2 * time.Minute
	oauthAccessTTL   = time.Hour
	oauthRefreshTTL  = 90 * 24 * time.Hour
	oauthMaxClients  = 500
	oauthMaxPending  = 256
	oauthTouchEvery  = 10 * time.Minute
	oauthAccessPfx   = "mwa_"
	oauthRefreshPfx  = "mwr_"
	oauthMaxRedirect = 5
)

type oauthCode struct {
	clientID    string
	userID      int64
	redirectURI string
	challenge   string
	exp         time.Time
}

// oauthCodes는 대기 중인 인가 코드다(코드 해시 → 내용).
type oauthCodes struct {
	mu sync.Mutex
	m  map[string]oauthCode
}

func (c *oauthCodes) put(code string, v oauthCode, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]oauthCode{}
	}
	for k, x := range c.m {
		if !now.Before(x.exp) {
			delete(c.m, k)
		}
	}
	if len(c.m) >= oauthMaxPending {
		return false
	}
	c.m[hashHex(code)] = v
	return true
}

func (c *oauthCodes) take(code string, now time.Time) (oauthCode, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := hashHex(code)
	v, ok := c.m[k]
	delete(c.m, k)
	return v, ok && now.Before(v.exp)
}

func hashTok(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func hashHex(s string) string { return hex.EncodeToString(hashTok(s)) }

func randToken(prefix string) (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// origin은 바깥에서 보는 주소(https://host)다. 인증 설정이 있을 때만 쓴다.
func (s *Server) origin() string { return s.o.Auth.Origin() }

func (s *Server) mcpResource() string { return s.origin() + "/mcp" }

func (s *Server) resourceMetaURL() string {
	return s.origin() + "/.well-known/oauth-protected-resource/mcp"
}

// oauthOn은 OAuth 엔드포인트를 감싼다. 인증 설정이 없으면 404.
func (s *Server) oauthOn(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.o.Auth == nil {
			writeErr(w, http.StatusNotFound, "not_found", "로그인 설정이 없어 OAuth를 쓸 수 없어요.", 0)
			return
		}
		h(w, r)
	}
}

// --- 메타데이터 ---

func (s *Server) oauthResourceMeta(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=3600")
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 s.mcpResource(),
		"authorization_servers":    []string{s.origin()},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "my-weather",
	})
}

func (s *Server) oauthServerMeta(w http.ResponseWriter, r *http.Request) {
	o := s.origin()
	w.Header().Set("Cache-Control", "public, max-age=3600")
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                o,
		"authorization_endpoint":                o + "/oauth/authorize",
		"token_endpoint":                        o + "/oauth/token",
		"registration_endpoint":                 o + "/oauth/register",
		"response_types_supported":              []string{"code"},
		"response_modes_supported":              []string{"query"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
	})
}

// --- 오류 (RFC 6749 §5.2 형식) ---

func oauthErr(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]any{"error": code, "error_description": desc})
}

// --- 동적 클라이언트 등록 ---

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// validRedirect: https, loopback http, 또는 앱 전용 스킴(cursor:// 같은 것). fragment는 안 된다.
func validRedirect(raw string) bool {
	if len(raw) > 500 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Fragment != "" || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return u.Host != ""
	case "http":
		return isLoopback(u.Hostname())
	case "javascript", "data", "file", "vbscript", "blob", "about", "ws", "wss", "ftp":
		return false
	}
	return true
}

// redirectAllowed: 등록한 주소와 글자 그대로 같아야 한다. loopback http만 포트가 달라도 된다(RFC 8252 §7.3).
func redirectAllowed(c store.OAuthClient, raw string) bool {
	for _, reg := range c.RedirectURIs {
		if reg == raw {
			return true
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || !isLoopback(u.Hostname()) {
		return false
	}
	for _, reg := range c.RedirectURIs {
		ru, err := url.Parse(reg)
		if err == nil && ru.Scheme == "http" && ru.Hostname() == u.Hostname() && ru.Path == u.Path && ru.RawQuery == u.RawQuery {
			return true
		}
	}
	return false
}

func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	for utf8.RuneCountInString(s) > 60 {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return s
}

func (s *Server) oauthRegister(w http.ResponseWriter, r *http.Request) {
	var q struct {
		RedirectURIs []string `json:"redirect_uris"`
		ClientName   string   `json:"client_name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&q); err != nil {
		oauthErr(w, http.StatusBadRequest, "invalid_client_metadata", "request body must be a JSON object")
		return
	}
	if len(q.RedirectURIs) == 0 || len(q.RedirectURIs) > oauthMaxRedirect {
		oauthErr(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uris must have 1 to 5 entries")
		return
	}
	for _, u := range q.RedirectURIs {
		if !validRedirect(u) {
			oauthErr(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uris must be https, loopback http, or an app scheme")
			return
		}
	}
	id, err := randToken("mwc_")
	if err != nil {
		oauthErr(w, http.StatusInternalServerError, "server_error", "could not create client")
		return
	}
	c := store.OAuthClient{ID: id, Name: cleanName(q.ClientName), RedirectURIs: q.RedirectURIs}
	if c.Name == "" {
		c.Name = "이름 없는 앱"
	}
	now := s.o.Now()
	if err := s.o.DB.CreateOAuthClient(r.Context(), c, oauthMaxClients, now); err != nil {
		if errors.Is(err, store.ErrConflict) {
			s.log.Warn("oauth: client limit reached", "client_ip", info(r).ip)
			oauthErr(w, http.StatusServiceUnavailable, "temporarily_unavailable", "too many registered clients, try again later")
			return
		}
		s.log.Error("oauth: register", "err", err)
		oauthErr(w, http.StatusInternalServerError, "server_error", "could not create client")
		return
	}
	s.log.Info("oauth: client registered", "name", c.Name, "client_ip", info(r).ip)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  c.ID,
		"client_id_issued_at":        now.Unix(),
		"client_name":                c.Name,
		"redirect_uris":              c.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

// --- 인가 (동의 화면) ---

// authzReq는 인가 요청 값이다(쿼리 또는 동의 화면이 다시 보낸 본문).
type authzReq struct {
	ClientID            string `json:"client_id"`
	RedirectURI         string `json:"redirect_uri"`
	ResponseType        string `json:"response_type"`
	CodeChallenge       string `json:"code_challenge"`
	CodeChallengeMethod string `json:"code_challenge_method"`
	State               string `json:"state"`
	Resource            string `json:"resource"`
	Approve             bool   `json:"approve"`
}

// checkAuthz는 인가 요청을 확인한다. 클라이언트·돌아갈 주소가 틀리면 돌려보내지 않고 화면에 오류를 보인다.
func (s *Server) checkAuthz(ctx context.Context, q authzReq) (store.OAuthClient, *apiErr) {
	bad := func(msg string) (store.OAuthClient, *apiErr) {
		return store.OAuthClient{}, &apiErr{status: http.StatusBadRequest, code: "bad_request", msg: msg}
	}
	if q.ClientID == "" || len(q.ClientID) > 100 {
		return bad("연결하려는 앱을 알 수 없어요. 앱에서 다시 시도해 주세요.")
	}
	c, err := s.o.DB.OAuthClientByID(ctx, q.ClientID)
	if errors.Is(err, store.ErrNotFound) {
		return bad("등록되지 않은 앱이에요. 앱에서 연결을 지우고 다시 추가해 주세요.")
	}
	if err != nil {
		return store.OAuthClient{}, s.internalErr("oauth: client", err)
	}
	if !redirectAllowed(c, q.RedirectURI) {
		return bad("앱이 등록한 주소와 돌아갈 주소가 달라요.")
	}
	if q.ResponseType != "code" {
		return bad("지원하지 않는 요청 형식이에요.")
	}
	if q.CodeChallengeMethod != "S256" || len(q.CodeChallenge) < 43 || len(q.CodeChallenge) > 128 {
		return bad("앱이 PKCE(S256)를 보내지 않았어요.")
	}
	if len(q.State) > 1000 {
		return bad("요청이 너무 길어요.")
	}
	if res := strings.TrimRight(q.Resource, "/"); res != "" && !strings.EqualFold(res, s.mcpResource()) && !strings.EqualFold(res, s.origin()) {
		return bad("이 서버의 MCP 주소가 아니에요.")
	}
	return c, nil
}

// redirectHost는 동의 화면에 보여 줄 돌아갈 곳이다.
func redirectHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if u.Host == "" {
		return u.Scheme + "://"
	}
	return u.Host
}

func withQuery(raw string, kv ...string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			q.Set(kv[i], kv[i+1])
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// oauthAuthorizePage는 동의 화면(SPA)이다. 다른 사이트가 틀 안에 넣지 못하게 한다.
func (s *Server) oauthAuthorizePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	s.o.Web.ServeHTTP(w, r)
}

func (s *Server) oauthAuthorizeInfo(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	q := authzReq{
		ClientID: v.Get("client_id"), RedirectURI: v.Get("redirect_uri"), ResponseType: v.Get("response_type"),
		CodeChallenge: v.Get("code_challenge"), CodeChallengeMethod: v.Get("code_challenge_method"),
		State: v.Get("state"), Resource: v.Get("resource"),
	}
	w.Header().Set("Cache-Control", "private, no-store")
	c, ae := s.checkAuthz(r.Context(), q)
	if ae != nil {
		writeErr(w, ae.status, ae.code, ae.msg, 0)
		return
	}
	_, signedIn := s.session(w, r)
	writeJSON(w, http.StatusOK, map[string]any{
		"client_name": c.Name, "redirect_host": redirectHost(q.RedirectURI), "signed_in": signedIn,
	})
}

func (s *Server) oauthAuthorizeDecide(w http.ResponseWriter, r *http.Request) {
	var q authzReq
	if !readJSON(w, r, &q) {
		return
	}
	c, ae := s.checkAuthz(r.Context(), q)
	if ae != nil {
		writeErr(w, ae.status, ae.code, ae.msg, 0)
		return
	}
	if !q.Approve {
		writeJSON(w, http.StatusOK, map[string]any{"redirect": withQuery(q.RedirectURI, "error", "access_denied", "state", q.State)})
		return
	}
	code, err := randToken("")
	if err != nil {
		s.internal(w, "oauth: code", err)
		return
	}
	now := s.o.Now()
	uid := s.uid(w, r)
	if !s.codes.put(code, oauthCode{clientID: c.ID, userID: uid, redirectURI: q.RedirectURI, challenge: q.CodeChallenge, exp: now.Add(oauthCodeTTL)}, now) {
		writeErr(w, http.StatusServiceUnavailable, "upstream_unavailable", "지금은 연결할 수 없어요. 잠시 뒤 다시 시도해 주세요.", time.Minute)
		return
	}
	s.log.Info("oauth: approved", "client", c.Name, "user", uid)
	writeJSON(w, http.StatusOK, map[string]any{"redirect": withQuery(q.RedirectURI, "code", code, "state", q.State)})
}

// --- 토큰 ---

func (s *Server) newTokens(now time.Time) (access, refresh string, t store.OAuthTokens, err error) {
	if access, err = randToken(oauthAccessPfx); err != nil {
		return
	}
	if refresh, err = randToken(oauthRefreshPfx); err != nil {
		return
	}
	t = store.OAuthTokens{
		AccessHash: hashTok(access), AccessExpires: now.Add(oauthAccessTTL),
		RefreshHash: hashTok(refresh), RefreshExpires: now.Add(oauthRefreshTTL),
	}
	return
}

func (s *Server) oauthToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthErr(w, http.StatusBadRequest, "invalid_request", "body must be application/x-www-form-urlencoded")
		return
	}
	f := r.PostForm
	clientID := f.Get("client_id")
	if clientID == "" {
		clientID, _, _ = r.BasicAuth() // 일부 클라이언트는 공개 클라이언트 ID를 Basic으로 보낸다
		if u, err := url.QueryUnescape(clientID); err == nil {
			clientID = u
		}
	}
	if clientID == "" {
		oauthErr(w, http.StatusBadRequest, "invalid_request", "client_id is required")
		return
	}
	ctx, now := r.Context(), s.o.Now()
	access, refresh, t, err := s.newTokens(now)
	if err != nil {
		s.log.Error("oauth: token", "err", err)
		oauthErr(w, http.StatusInternalServerError, "server_error", "could not issue token")
		return
	}
	switch f.Get("grant_type") {
	case "authorization_code":
		c, ok := s.codes.take(f.Get("code"), now)
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		pkce := base64.RawURLEncoding.EncodeToString(sum[:])
		if !ok || c.clientID != clientID || c.redirectURI != f.Get("redirect_uri") ||
			subtle.ConstantTimeCompare([]byte(pkce), []byte(c.challenge)) != 1 {
			oauthErr(w, http.StatusBadRequest, "invalid_grant", "authorization code is invalid, expired or already used")
			return
		}
		if err := s.o.DB.CreateOAuthGrant(ctx, clientID, c.userID, t, now); err != nil {
			s.log.Error("oauth: grant", "err", err)
			oauthErr(w, http.StatusInternalServerError, "server_error", "could not issue token")
			return
		}
	case "refresh_token":
		err := s.o.DB.RotateOAuthGrant(ctx, clientID, hashTok(f.Get("refresh_token")), t, now)
		if errors.Is(err, store.ErrNotFound) {
			oauthErr(w, http.StatusBadRequest, "invalid_grant", "refresh token is invalid, expired or already used")
			return
		}
		if err != nil {
			s.log.Error("oauth: refresh", "err", err)
			oauthErr(w, http.StatusInternalServerError, "server_error", "could not issue token")
			return
		}
	default:
		oauthErr(w, http.StatusBadRequest, "unsupported_grant_type", "use authorization_code or refresh_token")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": access, "token_type": "Bearer", "expires_in": int(oauthAccessTTL.Seconds()), "refresh_token": refresh,
	})
}

// --- /mcp 토큰 검사 ---

// mcpCaller는 MCP 요청을 보낸 쪽이다. uid 0은 로그인 없는 서버 안 요청(인증 설정이 없을 때만).
type mcpCaller struct {
	key string // 요청 제한 키
	uid int64
}

// mcpAuth는 Bearer 토큰을 확인한다. 실패하면 응답을 쓰고 ok=false.
func (s *Server) mcpAuth(w http.ResponseWriter, r *http.Request) (mcpCaller, bool) {
	if s.o.Auth == nil {
		if info(r).key == ratelimit.KeyLocal {
			return mcpCaller{key: ratelimit.KeyLocal}, true
		}
		notConfigured(w, "로그인")
		return mcpCaller{}, false
	}
	deny := func(extra string) (mcpCaller, bool) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+s.resourceMetaURL()+`"`+extra)
		writeErr(w, http.StatusUnauthorized, "unauthorized", "OAuth 토큰이 필요해요.", 0)
		return mcpCaller{}, false
	}
	scheme, tok, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	tok = strings.TrimSpace(tok)
	if !strings.EqualFold(scheme, "Bearer") || tok == "" {
		return deny("")
	}
	if !strings.HasPrefix(tok, oauthAccessPfx) || len(tok) > 100 {
		return deny(`, error="invalid_token"`)
	}
	now := s.o.Now()
	g, err := s.o.DB.OAuthGrantByAccess(r.Context(), hashTok(tok), now)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			s.internal(w, "mcp: token lookup", err)
			return mcpCaller{}, false
		}
		return deny(`, error="invalid_token", error_description="token is invalid or expired"`)
	}
	if now.Unix()-g.LastUsedAt >= int64(oauthTouchEvery/time.Second) {
		if err := s.o.DB.TouchOAuthGrant(r.Context(), g.ID, now); err != nil {
			s.log.Warn("mcp: touch grant", "err", err)
		}
	}
	return mcpCaller{key: "user:" + strconv.FormatInt(g.UserID, 10), uid: g.UserID}, true
}

// --- 내 연결 ---

func (s *Server) oauthGrants(w http.ResponseWriter, r *http.Request) {
	gs, err := s.o.DB.OAuthGrants(r.Context(), s.uid(w, r), s.o.Now())
	if err != nil {
		s.internal(w, "oauth: grants", err)
		return
	}
	items := []map[string]any{}
	for _, g := range gs {
		items = append(items, map[string]any{"id": g.ID, "name": g.ClientName, "created_at": ts(g.CreatedAt), "last_used_at": ts(g.LastUsedAt)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) oauthGrantDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		err = s.o.DB.DeleteOAuthGrant(r.Context(), s.uid(w, r), id)
	}
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || id <= 0 {
			writeErr(w, http.StatusNotFound, "not_found", "없는 연결이에요.", 0)
			return
		}
		s.internal(w, "oauth: grant delete", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
