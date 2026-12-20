package server

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS users(
  id INTEGER PRIMARY KEY, name TEXT UNIQUE NOT NULL, pass_hash TEXT NOT NULL,
  totp_secret TEXT NOT NULL DEFAULT '', totp_confirmed INTEGER NOT NULL DEFAULT 0,
  totp_last_step INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS recovery_codes(
  user_id INTEGER NOT NULL, code_hash TEXT NOT NULL, used INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(user_id,code_hash));
CREATE TABLE IF NOT EXISTS sessions(
  token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL, created INTEGER NOT NULL, last_seen INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS audit(
  id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, actor TEXT NOT NULL, action TEXT NOT NULL,
  detail TEXT NOT NULL DEFAULT '', ip TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS enroll_tokens(
  token_hash TEXT PRIMARY KEY, expires INTEGER NOT NULL, used INTEGER NOT NULL DEFAULT 0, created_by TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS machines(
  id TEXT PRIMARY KEY, name TEXT NOT NULL, os TEXT NOT NULL DEFAULT '', key_hash TEXT NOT NULL,
  created INTEGER NOT NULL, last_seen INTEGER NOT NULL DEFAULT 0, revoked INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS api_tokens(
  id TEXT PRIMARY KEY, name TEXT NOT NULL, token_hash TEXT NOT NULL, created INTEGER NOT NULL,
  last_used INTEGER NOT NULL DEFAULT 0, revoked INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS commands(
  id TEXT PRIMARY KEY, machine TEXT NOT NULL, actor TEXT NOT NULL, cmd TEXT NOT NULL, timeout INTEGER NOT NULL,
  state TEXT NOT NULL, exit INTEGER NOT NULL DEFAULT 0, stdout TEXT NOT NULL DEFAULT '', stderr TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL, finished INTEGER NOT NULL DEFAULT 0);
`

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite is single-writer; one connection avoids lock errors
	if _, err = db.Exec(schema); err != nil {
		return db, err
	}
	db.Exec(`ALTER TABLE users ADD COLUMN role TEXT NOT NULL DEFAULT 'admin'`) // 'viewer' = read-only login
	db.Exec(`ALTER TABLE commands ADD COLUMN script TEXT NOT NULL DEFAULT ''`) // which saved script made this command (run history)
	db.Exec(`ALTER TABLE machines ADD COLUMN rustdesk_id TEXT NOT NULL DEFAULT ''`) // fails harmlessly once the column exists
	db.Exec(`ALTER TABLE machines ADD COLUMN rd_state TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE machines ADD COLUMN rd_detail TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE machines ADD COLUMN rd_time INTEGER NOT NULL DEFAULT 0`)
	if _, err = db.Exec(schema2); err != nil {
		return db, err
	}
	if _, err = db.Exec(schemaAuto); err != nil {
		return db, err
	}
	if _, err = db.Exec(schemaLinks); err != nil {
		return db, err
	}
	db.Exec(`ALTER TABLE links ADD COLUMN icon TEXT NOT NULL DEFAULT ''`) // fails harmlessly once the column exists
	if _, err = db.Exec(schemaHV); err != nil {
		return db, err
	}
	if _, err = db.Exec(schemaStorage); err != nil {
		return db, err
	}
	if _, err = db.Exec(schemaNetwork); err != nil {
		return db, err
	}
	db.Exec(schemaNetworkActions)
	if _, err = db.Exec(schemaPatches); err != nil {
		return db, err
	}
	if _, err = db.Exec(schemaFlows + schemaFlowState + schemaFlowApprovals); err != nil {
		return db, err
	}
	if _, err = db.Exec(schemaUpdWin); err != nil {
		return db, err
	}
	if _, err = db.Exec(schemaChannels); err != nil {
		return db, err
	}
	if _, err = db.Exec(schemaGroups); err != nil {
		return db, err
	}
	db.Exec(`ALTER TABLE groups ADD COLUMN color TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE machines ADD COLUMN alerts_off INTEGER NOT NULL DEFAULT 0`)
	db.Exec(`ALTER TABLE machines ADD COLUMN kind TEXT NOT NULL DEFAULT ''`)     // what the agent last detected
	db.Exec(`ALTER TABLE machines ADD COLUMN kind_set TEXT NOT NULL DEFAULT ''`) // the admin's own choice; wins over detection
	db.Exec(`ALTER TABLE machines ADD COLUMN roles TEXT`) // NULL = never set (gets the seed below); "" = cleared on purpose
	// Batch enrol tokens: how many machines may use one token, a label, and revoke.
	db.Exec(`ALTER TABLE api_tokens ADD COLUMN scope TEXT NOT NULL DEFAULT ''`) // "" = run commands; "enroll" = create enroll tokens only
	db.Exec(`ALTER TABLE enroll_tokens ADD COLUMN max_uses INTEGER NOT NULL DEFAULT 1`)
	db.Exec(`ALTER TABLE enroll_tokens ADD COLUMN uses INTEGER NOT NULL DEFAULT 0`)
	db.Exec(`ALTER TABLE enroll_tokens ADD COLUMN label TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE enroll_tokens ADD COLUMN revoked INTEGER NOT NULL DEFAULT 0`)
	db.Exec(`ALTER TABLE alert_state ADD COLUMN ack INTEGER NOT NULL DEFAULT 0`) // the "since" a person dismissed; a new firing has a new since
	db.Exec(`ALTER TABLE kb ADD COLUMN category TEXT NOT NULL DEFAULT 'How-to'`) // existing notes are all how-tos
	return db, nil
}

// randToken returns a URL-safe random secret of n bytes.
func randToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// hashToken is for high-entropy tokens only (sessions, agent keys); passwords use argon2.
func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func now() int64 { return time.Now().Unix() }

func (s *Server) audit(actor, action, detail, ip string) {
	s.db.Exec(`INSERT INTO audit(ts,actor,action,detail,ip) VALUES(?,?,?,?,?)`, now(), actor, action, detail, ip)
}
