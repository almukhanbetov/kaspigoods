-- KASPIGOODS STAGE 06: вход администраторов по логину и паролю.
--
-- admin_users          — учётные записи людей. Пароль хранится только как Argon2id (PHC-строка);
-- admin_sessions       — серверные сессии: в базе SHA-256 токена, сам токен есть только в HttpOnly-cookie;
-- admin_login_attempts — счётчики неудачных попыток входа (ограничение перебора переживает перезапуск API);
-- admin_auth_events    — журнал событий авторизации (только добавление).
-- API-токены (api_clients) не меняются: они остаются для интеграций и автоматизации.
-- Учётная запись по умолчанию не создаётся: importer users create.

-- +goose Up

-- product:write — правка товаров без права менять категории, характеристики и справочники (catalog:write включает его).
-- +goose StatementBegin
CREATE FUNCTION all_permissions() RETURNS text[] LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT ARRAY['catalog:read','catalog:write','product:write','import:read','import:run','import:cancel',
               'mapping:read','mapping:confirm','translation:review','clients:manage','audit:read','purchase:read']
$$;
-- +goose StatementEnd
ALTER TABLE api_clients DROP CONSTRAINT api_clients_permissions_check;
ALTER TABLE api_clients ADD CONSTRAINT api_clients_permissions_check CHECK (permissions <@ all_permissions());

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION role_permissions(p_role text) RETURNS text[] LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT CASE p_role
    WHEN 'admin'    THEN all_permissions()
    WHEN 'importer' THEN ARRAY['catalog:read','import:read','import:run','import:cancel','mapping:read']
    WHEN 'reviewer' THEN ARRAY['catalog:read','import:read','mapping:read','mapping:confirm','translation:review','audit:read']
    WHEN 'reader'   THEN ARRAY['catalog:read']
    WHEN 'operator' THEN ARRAY['catalog:read','product:write','import:read','import:run','mapping:read']
    WHEN 'viewer'   THEN ARRAY['catalog:read','import:read','mapping:read']
    ELSE ARRAY[]::text[] END
$$;
-- +goose StatementEnd

CREATE TABLE admin_users (
  id                  bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  login               text NOT NULL UNIQUE CHECK (login ~ '^[a-z0-9][a-z0-9._@-]{2,63}$'),
  display_name        text NOT NULL CHECK (length(btrim(display_name)) BETWEEN 1 AND 200),
  role                text NOT NULL CHECK (role IN ('admin','operator','viewer')),
  permissions         text[] NOT NULL DEFAULT '{}' CHECK (permissions <@ all_permissions()),
  password_hash       text NOT NULL CHECK (password_hash LIKE '$argon2id$v=19$%'),
  password_changed_at timestamptz NOT NULL DEFAULT now(),
  is_active           boolean NOT NULL DEFAULT true,
  last_login_at       timestamptz,
  created_by          text,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER admin_users_set_updated_at BEFORE UPDATE ON admin_users FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE admin_sessions (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  user_id       bigint NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
  token_sha256  bytea NOT NULL UNIQUE CHECK (octet_length(token_sha256) = 32),
  created_at    timestamptz NOT NULL DEFAULT now(),
  last_seen_at  timestamptz NOT NULL DEFAULT now(),
  expires_at    timestamptz NOT NULL,
  ip            text,
  user_agent    text,
  revoked_at    timestamptz,
  revoke_reason text CHECK (revoke_reason IN ('logout','relogin','user','operator','password','disabled')),
  CHECK (expires_at > created_at),
  CHECK ((revoked_at IS NULL) = (revoke_reason IS NULL))
);
CREATE INDEX admin_sessions_user_idx ON admin_sessions (user_id) WHERE revoked_at IS NULL;
CREATE INDEX admin_sessions_expires_idx ON admin_sessions (expires_at);

CREATE TABLE admin_login_attempts (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  login_sha256  bytea NOT NULL CHECK (octet_length(login_sha256) = 32),
  ip_key        text NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX admin_login_attempts_login_idx ON admin_login_attempts (login_sha256, created_at);
CREATE INDEX admin_login_attempts_ip_idx ON admin_login_attempts (ip_key, created_at);

CREATE TABLE admin_auth_events (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  occurred_at timestamptz NOT NULL DEFAULT now(),
  event       text NOT NULL CHECK (event IN ('login_success','login_failed','login_blocked','logout','session_revoked',
                'password_changed','password_failed','user_created','user_updated','user_disabled','user_enabled','user_unlocked')),
  user_id     bigint REFERENCES admin_users(id) ON DELETE SET NULL,
  login       text,
  session_id  bigint,
  ip          text,
  user_agent  text,
  actor       text NOT NULL,
  details     jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX admin_auth_events_time_idx ON admin_auth_events (occurred_at DESC);
CREATE INDEX admin_auth_events_user_idx ON admin_auth_events (user_id, occurred_at DESC);

COMMENT ON TABLE admin_users IS 'Учётные записи интерфейса управления: логин, роль, дополнительные полномочия, Argon2id-хеш пароля';
COMMENT ON COLUMN admin_users.permissions IS 'Дополнительные полномочия сверх роли (role_permissions()); назначаются только явно';
COMMENT ON COLUMN admin_users.password_hash IS 'PHC-строка Argon2id с солью; открытый пароль не хранится';
COMMENT ON TABLE admin_sessions IS 'Серверные сессии: SHA-256 токена из HttpOnly-cookie, срок, простой, отзыв';
COMMENT ON TABLE admin_login_attempts IS 'Неудачные попытки входа за последние сутки: ограничение по логину и адресу';
COMMENT ON COLUMN admin_login_attempts.login_sha256 IS 'Хеш введённого логина: в поле могли ошибочно ввести пароль';
COMMENT ON TABLE admin_auth_events IS 'Журнал авторизации: входы, отказы, выходы, отзыв сессий, изменения учётных записей; паролей и токенов нет';
COMMENT ON COLUMN admin_auth_events.login IS 'Логин существующей учётной записи; введённый неизвестный логин не записывается';

GRANT SELECT, UPDATE ON admin_users TO kaspigoods_api;
GRANT SELECT, INSERT, UPDATE, DELETE ON admin_sessions, admin_login_attempts TO kaspigoods_api;
GRANT SELECT, INSERT ON admin_auth_events TO kaspigoods_api;
GRANT SELECT, INSERT, UPDATE ON admin_users TO kaspigoods_importer;
GRANT SELECT, INSERT, UPDATE, DELETE ON admin_sessions, admin_login_attempts TO kaspigoods_importer;
GRANT SELECT, INSERT ON admin_auth_events TO kaspigoods_importer;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO kaspigoods_api, kaspigoods_importer;
GRANT EXECUTE ON FUNCTION all_permissions() TO kaspigoods_api, kaspigoods_importer;

-- +goose Down
DROP TABLE admin_auth_events;
DROP TABLE admin_login_attempts;
DROP TABLE admin_sessions;
DROP TABLE admin_users;
UPDATE api_clients SET permissions = array_remove(permissions, 'product:write') WHERE 'product:write' = ANY(permissions);
ALTER TABLE api_clients DROP CONSTRAINT api_clients_permissions_check;
ALTER TABLE api_clients ADD CONSTRAINT api_clients_permissions_check CHECK (permissions <@ ARRAY[
  'catalog:read','catalog:write','import:read','import:run','import:cancel',
  'mapping:read','mapping:confirm','translation:review','clients:manage','audit:read','purchase:read']::text[]);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION role_permissions(p_role text) RETURNS text[] LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT CASE p_role
    WHEN 'admin'    THEN ARRAY['catalog:read','catalog:write','import:read','import:run','import:cancel',
                               'mapping:read','mapping:confirm','translation:review','clients:manage','audit:read','purchase:read']
    WHEN 'importer' THEN ARRAY['catalog:read','import:read','import:run','import:cancel','mapping:read']
    WHEN 'reviewer' THEN ARRAY['catalog:read','import:read','mapping:read','mapping:confirm','translation:review','audit:read']
    WHEN 'reader'   THEN ARRAY['catalog:read']
    ELSE ARRAY[]::text[] END
$$;
-- +goose StatementEnd
DROP FUNCTION all_permissions();
