package fog

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"myweather/internal/kst"
)

const sample = `#START7777
# YYMMDDHHMI   STN         LON.         LAT.  S   VIS1  VIS10    WW1   WW15
#        KST    ID        (deg)        (deg)       (m)    (m)
202611110620   108 126.96579742  37.57141876  1    640   -999     30   -999
202611110620   119 126.98300171  37.25746155  2  21140   -999   -999   -999
202611110620   127 127.95249939  36.97045135  2   7622   -999      4   -999
202611110620   999 126.92000000  37.55000000  2   -999   -999   -999   -999
#7777END
`

func newTest(t *testing.T, now *time.Time) (*Client, *int32) {
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&n, 1)
		if r.URL.Query().Get("authKey") != "K" {
			w.WriteHeader(403)
			return
		}
		fmt.Fprint(w, sample)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL, "K", nil)
	c.now = func() time.Time { return *now }
	return c, &n
}

func TestGet(t *testing.T) {
	now := time.Date(2026, 11, 11, 6, 25, 0, 0, kst.Loc)
	c, calls := newTest(t, &now)
	// 서울 종로(108 관측소 2km): 시정 640m, 현천 30 → 안개
	if n := c.Get(context.Background(), 37.584, 126.970); n == nil || !n.Fog || n.Station != 108 || n.Vis != 640 {
		t.Fatalf("seoul %+v", n)
	}
	// 수원(119 근처): 시정 21km → 안개 아님
	if n := c.Get(context.Background(), 37.26, 126.99); n == nil || n.Fog || n.Station != 119 {
		t.Fatalf("suwon %+v", n)
	}
	// 값 없는 관측소(999)는 건너뛰고, 15km 안에 다른 관측소가 없으면 nil
	if n := c.Get(context.Background(), 37.55, 126.92); n != nil && n.Station == 999 {
		t.Fatalf("empty station used %+v", n)
	}
	// 제주: 근처 관측소 없음
	if n := c.Get(context.Background(), 33.5, 126.5); n != nil {
		t.Fatalf("jeju %+v", n)
	}
	if *calls != 1 {
		t.Fatalf("calls %d", *calls)
	}
	// 10분 지나면 다시 받는다
	now = now.Add(11 * time.Minute)
	c.Get(context.Background(), 37.584, 126.970)
	if *calls != 2 {
		t.Fatalf("calls %d", *calls)
	}
	// 자료가 40분 넘게 오래되면 쓰지 않는다
	now = now.Add(40 * time.Minute)
	if n := c.Get(context.Background(), 37.584, 126.970); n != nil {
		t.Fatalf("stale %+v", n)
	}
}

// newSlow의 서버는 요청마다 answer가 참일 때만 답하고, 아니면 접속만 잡고 있는다.
func newSlow(t *testing.T, answer func(n int32) bool) (*Client, *atomic.Int32) {
	var n atomic.Int32
	over := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if answer(n.Add(1)) {
			fmt.Fprint(w, sample)
			return
		}
		select {
		case <-r.Context().Done():
		case <-over:
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(over) }) // 서버를 닫기 전에 잡고 있던 요청을 놓는다
	c := New(srv.URL, "K", slog.New(slog.DiscardHandler))
	c.now = func() time.Time { return time.Date(2026, 11, 11, 6, 25, 0, 0, kst.Loc) }
	return c, &n
}

// API허브가 접속만 받고 답하지 않으면 같은 요청 안에서 새로 묻는다.
func TestSilenceIsAskedAgain(t *testing.T) {
	c, calls := newSlow(t, func(n int32) bool { return n > 1 })
	c.patience = []time.Duration{50 * time.Millisecond, 5 * time.Second}
	if n := c.Get(context.Background(), 37.584, 126.970); n == nil || !n.Fog || calls.Load() != 2 {
		t.Fatalf("%+v after %d calls", n, calls.Load())
	}
}

// 끝까지 답이 없으면 정해진 만큼만 묻고, 바로 다음 요청에는 묻지 않는다.
func TestSilenceEnds(t *testing.T) {
	c, calls := newSlow(t, func(int32) bool { return false })
	c.patience = []time.Duration{20 * time.Millisecond, 20 * time.Millisecond}
	for range 2 {
		if n := c.Get(context.Background(), 37.584, 126.970); n != nil || calls.Load() != 2 {
			t.Fatalf("%+v after %d calls", n, calls.Load())
		}
	}
}

// 기다리던 요청이 먼저 끝나도 받기는 계속되고, 그 표를 다음 요청이 쓴다.
func TestLoadOutlivesRequest(t *testing.T) {
	go1 := make(chan struct{})
	c, calls := newSlow(t, func(int32) bool { <-go1; return true })
	c.patience = []time.Duration{5 * time.Second}
	gone, leave := context.WithCancel(context.Background())
	leave()
	if n := c.Get(gone, 37.584, 126.970); n != nil {
		t.Fatalf("nothing has arrived yet: %+v", n)
	}
	close(go1)
	if n := c.Get(context.Background(), 37.584, 126.970); n == nil || !n.Fog || calls.Load() != 1 {
		t.Fatalf("%+v after %d calls", n, calls.Load())
	}
}

// 쉼표로 나눈 행. 행 사이에 기상청 서버의 오류 문구가 섞여 와도 건너뛴다.
func TestParseCommas(t *testing.T) {
	got, err := parse(strings.NewReader(`#START7777
# YYMMDDHHMI, STN, LON, LAT, S, VIS1, VIS10, WW1, WW15
[ VISM ] File not opened (/DATA/SFC/VISDB/202612/26/SFC_VISDB_VISM+vLV1_K+2026122610.bin,r) : No such file or directory
202612261002, 45, 128.11805725, 34.91888809, 1, 640, -999, 30, -999
#7777END
`))
	want := obs{at: time.Date(2026, 12, 26, 10, 2, 0, 0, kst.Loc), stn: 45, lat: 34.91888809, lon: 128.11805725, vis: 640, ww: 30}
	if err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestNilWithoutKey(t *testing.T) {
	if New("", "", nil) != nil {
		t.Fatal("want nil")
	}
	var c *Client
	if c.Get(context.Background(), 37, 127) != nil {
		t.Fatal("nil client")
	}
}
