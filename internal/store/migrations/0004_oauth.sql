-- MCP용 OAuth: 동적 등록한 클라이언트와, 사용자가 허용한 연결(토큰 한 쌍).
-- 토큰은 해시만 둔다. 인가 코드는 2분짜리라 메모리에만 둔다.

CREATE TABLE oauth_client (
  id            TEXT    PRIMARY KEY,
  name          TEXT    NOT NULL,
  redirect_uris TEXT    NOT NULL, -- JSON 배열
  created_at    INTEGER NOT NULL
);

CREATE TABLE oauth_grant (
  id                 INTEGER PRIMARY KEY,
  client_id          TEXT    NOT NULL REFERENCES oauth_client(id),
  user_id            INTEGER NOT NULL REFERENCES app_user(id),
  access_hash        BLOB    NOT NULL UNIQUE,
  access_expires_at  INTEGER NOT NULL,
  refresh_hash       BLOB    NOT NULL UNIQUE,
  refresh_expires_at INTEGER NOT NULL,
  created_at         INTEGER NOT NULL,
  last_used_at       INTEGER NOT NULL
);

CREATE INDEX oauth_grant_user ON oauth_grant (user_id, id);
CREATE INDEX oauth_grant_client ON oauth_grant (client_id);
