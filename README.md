# my-weather

어제부터 예보 끝까지 한 줄로 보는 날씨. 지금 날씨에 맞춘 배경 모션 위에 시간별 그래프, 같은 시각 비교, 일별 요약을 보여 주는 개인용 날씨 웹앱(PWA)입니다. 기상청 단기예보를 직접 모으고, 지난 관측값을 쌓아 두었다가 "어제 이 시간"과 비교해 줍니다.

<p>
  <img src="docs/screenshots/mobile-home.png" width="260" alt="모바일 첫 화면: 지금 날씨, 시간별 그래프, 상세 카드">
  <img src="docs/screenshots/mobile-compare.png" width="260" alt="모바일: 일별 요약과 같은 시각 비교 표">
  <img src="docs/screenshots/mobile-motion.png" width="260" alt="날씨 모션 장면 모음">
</p>

<img src="docs/screenshots/desktop.png" alt="PC 화면: 위쪽 하늘 모션, 장소 목록, 시간별 그래프">

## 기능

- **시간별 그래프**: 어제 00시부터 예보 끝(최대 4~5일 뒤)까지 한 줄. 지금 근처는 1시간, 나머지는 3시간 칸. 기온 곡선은 기온에 따라 색이 바뀌고, 강수확률·강수량이 함께 나옵니다(PC는 바람·습도 줄까지). 칸을 누르면 아래 카드에 자세히 나옵니다.
- **지난 기록**: 초단기실황을 매시간 저장해서, 기상청이 하루만 보관하는 관측값도 어제까지 이어서 보여 줍니다.
- **같은 시각 비교**: 어제·오늘·내일·모레를 0~21시(3시간 간격) 한 표로. 칸마다 날씨, 기온, 강수량/강수확률, 풍속. 폰에서는 날짜가 열이라 같은 시각이 가로 한 줄로 읽힙니다.
- **날씨 모션**: 지금 날씨와 시간대에 맞춘 배경. 해·달(위상), 구름, 비·눈(세기와 바람 방향), 천둥번개, 안개, 황사. 설정의 "날씨 모션 보기"에서 26개 장면을 미리 볼 수 있습니다. 움직임 줄이기 설정이면 멈춘 한 장면만 그립니다.
- **미세먼지·안개**: 가까운 측정소의 미세먼지 등급(에어코리아), 가까운 관측소의 시정으로 판단한 안개(기상청 API허브).
- **장소**: 행정동 이름과 역·공원·가게 등 장소 검색(카카오 키 설정 시), 현재 위치. 위치 권한이 이미 허용된 경우 첫 방문에 현재 위치를 불러옵니다. 공유 장소와 알림 링크는 우선합니다. 즐겨찾기한 장소는 서버가 정기적으로 모읍니다.
- **기상청 바로가기**: 설정에서 기상청 홈페이지를 엽니다.
- **로그인과 알림**: 패스키(Face ID·지문) 로그인. 사람마다 자기 즐겨찾기. 웹 푸시로 "곧 비"(1~3시간 안에 비·눈 시작)와 "전날 밤"(22시, 내일 비 예보) 알림.
- **PWA**: 홈 화면에 추가해서 앱처럼 쓰고, 연결이 끊기거나 서버가 응답하지 않으면 마지막으로 받은 날씨를 받은 시각과 함께 보여 줍니다.
- **PC 화면**: 위쪽 하늘 모션, 왼쪽 장소 목록, 오른쪽 그래프·상세 카드·비교 표.

<img src="docs/screenshots/desktop-compare.png" alt="PC 화면: 상세 카드, 같은 시각 비교, 일별">

## 구성

| | |
|---|---|
| 서버 | Go 1.26 단일 바이너리. 수집기 + HTTP API + 알림. SQLite(순수 Go 드라이버) |
| 웹 | SvelteKit(Svelte 5, adapter-static) PWA. 빌드 결과를 Go 바이너리에 넣어서 함께 서비스 |
| 데이터 | 기상청 단기예보 조회서비스(초단기실황·초단기예보·단기예보), 에어코리아 대기오염정보, 기상청 API허브(AWS 시정) |

```
cmd/myweather/     실행 파일 (migrate, serve, enroll-token, vapid-keygen, backup)
internal/
  collector/       기상청 정기 수집 + 처음 보는 격자 즉시 조회
  timeline/        칸 나누기, 출처 고르기, 3시간 집계, 체감온도, 요약, 일별
  httpapi/         공개 API, 즐겨찾기·설정 API, MCP 서버, 레이트 리밋
  auth/ push/      패스키(WebAuthn), 웹 푸시(VAPID)
  air/ fog/        미세먼지, 안개
  grid/            행정동 → 기상청 격자 표, 검색
  store/           SQLite 저장소와 마이그레이션
  webui/           웹 빌드 결과를 embed로 서비스
web/               SvelteKit 앱
```

## 실행

### 준비물

- Go 1.26, Node.js 22 이상
- [공공데이터포털](https://www.data.go.kr) 인증키(인코딩 값). 아래 서비스를 활용신청해 둡니다.
  - 기상청_단기예보 조회서비스 (필수)
  - 한국환경공단_에어코리아_대기오염정보, 측정소정보 (미세먼지. 없으면 미세먼지 없이 동작)
- [기상청 API허브](https://apihub.kma.go.kr) 인증키 (선택. 없으면 안개 없이 동작)

저장소 루트에 `.env`를 만듭니다(git에 올라가지 않습니다).

```
api_key = <공공데이터포털 인증키(인코딩)>
apihub_key = <API허브 인증키>
```

### 빌드와 실행

```bash
cd web && npm ci && npm run build && cd ..   # web/build → internal/webui/dist
go build -o myweather ./cmd/myweather
./myweather serve                            # DB 마이그레이션 후 수집기와 http://127.0.0.1:8080 시작
```

DB는 기본으로 `./var/myweather.sqlite3`에 생깁니다. 수집할 격자는 `MYWEATHER_GRIDS`(`nx,ny;nx,ny`)로 정합니다. 그 밖의 장소는 처음 열 때 즉시 조회합니다.

### 장소 검색 켜기

카카오 디벨로퍼스 앱 관리에서 **카카오맵 → 사용 설정 → 상태 ON**으로 바꿉니다. [카카오 로컬 API](https://developers.kakao.com/docs/latest/ko/local/dev-guide#search-by-keyword)에 사용할 앱의 **REST API 키**를 발급해 서버 환경변수 `KAKAO_REST_API_KEY`에 넣거나, 기존 키 파일(`MYWEATHER_ENV_FILE`, 기본 `.env`)에 `KAKAO_REST_API_KEY=...` 줄을 추가한 뒤 서버를 재시작합니다. 키 파일을 마운트하는 운영 배포에서는 같은 파일에 추가하면 됩니다. 키가 없으면 기존 행정구역 검색만 동작합니다. 키는 브라우저로 전달되지 않으며, 두 글자 이상의 검색어는 장소 조회에 필요할 때 카카오에 전송됩니다.

### 웹만 개발할 때

```bash
cd web
echo 'MW_API=http://127.0.0.1:8080' > .env.local   # /api를 넘길 서버
npm run dev
```

### 로그인·알림 켜기

패스키와 웹 푸시는 HTTPS 주소가 있어야 합니다.

```bash
./myweather vapid-keygen --out vapid.env           # 푸시 키(한 번만 만들고 보관)
MYWEATHER_RP_ID=weather.example.com \
MYWEATHER_VAPID_FILE=vapid.env \
./myweather serve
./myweather enroll-token                           # 첫 기기 등록 코드(10분, 1회용)
```

앱 설정(톱니 버튼) → 맨 아래 "정보" 칸을 빠르게 세 번 누르면 등록 화면이 나옵니다. 리버스 프록시 뒤에 둘 때는 `MYWEATHER_TRUSTED_PROXIES`에 프록시 대역을 넣어야 레이트 리밋이 실제 접속 IP 기준으로 동작합니다. 전체 환경변수는 `./myweather help`로 볼 수 있습니다.

### Tailscale 외부 접속이 느릴 때

Funnel로 공개한 경우 접속 경로는 `Funnel → 리버스 프록시 → Go 서버`입니다. 사이드카에서 Tailscale을 실행한다면 `tailscale funnel status`도 그 컨테이너 안에서 확인합니다. 아래 명령을 서버 내부에서는 Go 서버 주소로, 문제가 있는 외부 기기에서는 실제 HTTPS 주소로 실행해 첫 바이트 시간(TTFB)과 전체 시간을 비교합니다. 타임라인은 양쪽에서 같은 수집 대상 격자로 확인합니다.

```bash
base=http://127.0.0.1:8080   # 외부에서는 실제 HTTPS 주소
for path in / '/api/timeline?nx=59&ny=126'; do
  curl -fsS -o /dev/null -w 'HTTP %{http_code} dns=%{time_namelookup}s tls=%{time_appconnect}s ttfb=%{time_starttransfer}s total=%{time_total}s\n' "$base$path"
done
```

Go 요청 로그의 `ms`도 길면 앱에서 오래 걸린 것입니다. 처음 보는 격자는 기상청 자료를 받아야 할 수 있으며, 미세먼지와 안개는 동시에 조회해 최대 3초까지만 기다립니다. Go 로그는 짧지만 외부에서만 TTFB가 길면 프록시·Funnel 경로를, TTFB가 짧은데 화면이 늦으면 브라우저의 네트워크 기록에서 정적 파일 다운로드와 타임라인 요청을 확인합니다. 첫 화면을 그릴 때 SUIT 글꼴은 미리 내려받지 않고, 스타일이 글꼴을 요청할 때까지 시스템 글꼴로 표시합니다.

### MCP로 쓰기

서버가 `/mcp`에서 MCP 서버(Streamable HTTP)도 함께 엽니다. Claude 같은 AI 클라이언트에 주소를 등록하면 날씨를 물어볼 수 있습니다. 도구는 읽기만 합니다.

| 도구 | 하는 일 |
|---|---|
| `search_places` | 행정구역 이름으로 장소 찾기 |
| `get_weather` | 한 장소의 지금 날씨, 시간별 예보, 일별 요약, 미세먼지·안개. 장소는 이름·행정구역 코드·위경도 중 하나 |
| `list_favorites` | 로그인한 사용자의 즐겨찾기 장소 |

```bash
claude mcp add --transport http my-weather https://weather.example.com/mcp   # Claude Code
```

claude.ai에서는 설정 → 커넥터 → 커스텀 커넥터에 같은 주소를 넣습니다(외부에서 닿는 HTTPS 주소여야 합니다).

`/mcp`는 OAuth 토큰이 있어야 합니다. 클라이언트를 등록하면 브라우저에 동의 화면이 열리고, 패스키로 로그인해 허용하면 연결됩니다. 그래서 로그인 설정(`MYWEATHER_RP_ID`)이 켜져 있어야 하고, 패스키를 등록한 사용자만 쓸 수 있습니다. 연결한 앱은 앱 설정의 "연결된 앱"에서 끊습니다. 로그인 설정이 없는 개발 서버에서는 서버 안(loopback)에서 온 요청만 토큰 없이 받습니다.

### 테스트

```bash
go test ./...
cd web && npm run check
```

## 출처

- 날씨: 기상청 단기예보 조회서비스(공공데이터포털), 기상청 API허브
- 미세먼지: 한국환경공단 에어코리아
- 글꼴: [SUIT](https://sun.fo/suit/) (SIL Open Font License 1.1, `web/static/fonts/SUIT-LICENSE.txt`)

## 라이선스

코드는 [MIT](LICENSE). 글꼴(SUIT)은 OFL 1.1을 따릅니다.
