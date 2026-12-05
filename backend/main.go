// Facebook Page Dashboard backend.
//
// Standalone admin dashboard for Facebook Pages (E-commerce Myanmar first).
// Serves the React frontend and proxies Graph API calls server-side only.
// Page access tokens are stored encrypted (AES-256-GCM) in SQLite; they
// are never sent to the browser, never logged, and never in git.
package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"golang.org/x/crypto/bcrypt"
)

const graphBase = "https://graph.facebook.com/v27.0"

type config struct {
	Port               string
	AdminEmail         string
	AdminPassHash      string
	PageToken          string
	PageID             string
	PageName           string
	AppID              string
	AppSecret          string
	WebhookVerifyToken string
	DBPath             string
	TokenEncKey        []byte
	StaticDir          string
}

var cfg config

var db *sql.DB

// ---- sessions (in-memory only) ----

type session struct {
	email   string
	expires time.Time
}

var (
	sessions   = map[string]session{}
	sessionsMu sync.Mutex
)

func newSessionToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatal("rand read failed")
	}
	return hex.EncodeToString(b)
}

func createSession(w http.ResponseWriter, email string) {
	tok := newSessionToken()
	sessionsMu.Lock()
	sessions[tok] = session{email: email, expires: time.Now().Add(12 * time.Hour)}
	sessionsMu.Unlock()
	http.SetCookie(w, &http.Cookie{
		Name:     "fb_dash_session",
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   12 * 3600,
	})
}

func authedEmail(r *http.Request) (string, bool) {
	c, err := r.Cookie("fb_dash_session")
	if err != nil || c.Value == "" {
		return "", false
	}
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	s, ok := sessions[c.Value]
	if !ok || time.Now().After(s.expires) {
		delete(sessions, c.Value)
		return "", false
	}
	return s.email, true
}

func clearSession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("fb_dash_session"); err == nil {
		sessionsMu.Lock()
		delete(sessions, c.Value)
		sessionsMu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name: "fb_dash_session", Value: "", Path: "/",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: -1,
	})
}

// ---- login rate limiting (per IP, in-memory) ----

var (
	loginAttempts   = map[string][]time.Time{}
	loginAttemptsMu sync.Mutex
)

func loginAllowed(ip string) bool {
	loginAttemptsMu.Lock()
	defer loginAttemptsMu.Unlock()
	now := time.Now()
	atts := loginAttempts[ip]
	kept := atts[:0]
	for _, t := range atts {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	loginAttempts[ip] = kept
	if len(kept) >= 5 {
		return false
	}
	loginAttempts[ip] = append(loginAttempts[ip], now)
	return true
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https: data:; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com data:; script-src 'self'; connect-src 'self'")
		next.ServeHTTP(w, r)
	})
}

func requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := authedEmail(r); !ok {
			writeErr(w, http.StatusUnauthorized, "Not signed in.")
			return
		}
		next(w, r)
	}
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

var digitsOnly = regexp.MustCompile(`^[0-9]+$`)

func validID(s string) bool {
	return len(s) >= 5 && len(s) <= 32 && digitsOnly.MatchString(s)
}

// validConvID accepts the conversation-id formats Graph actually returns:
// a numeric id (5-64 digits), a "t_<digits>" thread id (the format
// /{page-id}/conversations returns), or a webhook-derived thread id of
// the form "psid:<digits>". The old version rejected "t_..." ids, so
// opening any stored conversation fell through to 404 "Not found."
func validConvID(s string) bool {
	if strings.HasPrefix(s, "psid:") {
		d := strings.TrimPrefix(s, "psid:")
		return len(d) >= 5 && len(d) <= 64 && digitsOnly.MatchString(d)
	}
	if strings.HasPrefix(s, "t_") {
		d := strings.TrimPrefix(s, "t_")
		return len(d) >= 5 && len(d) <= 64 && digitsOnly.MatchString(d)
	}
	return len(s) >= 5 && len(s) <= 64 && digitsOnly.MatchString(s)
}

// validPostID accepts a Graph post id: either a plain numeric id or
// "<page-id>_<post-id>" (digits, underscore, digits). The old validID
// check rejected the underscore form, so post detail always 404'd.
func validPostID(s string) bool {
	if len(s) < 5 || len(s) > 64 {
		return false
	}
	parts := strings.Split(s, "_")
	if len(parts) == 1 {
		return digitsOnly.MatchString(s)
	}
	if len(parts) != 2 {
		return false
	}
	return digitsOnly.MatchString(parts[0]) && digitsOnly.MatchString(parts[1])
}

// tokenEqual compares two secret strings in constant time.
func tokenEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// validateLink allows only public http/https URLs. Rejects localhost,
// private/reserved IPs and URLs with credentials.
func validateLink(raw string) bool {
	if raw == "" {
		return true
	}
	if len(raw) > 2048 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return false
		}
		return true
	}
	return true
}

// ---- token encryption (AES-256-GCM, random 12-byte nonce prepended) ----

// parseEncKey accepts a base64-encoded 32-byte key or 64 hex chars.
func parseEncKey(s string) ([]byte, error) {
	if s == "" {
		return nil, fmt.Errorf("empty key")
	}
	if len(s) == 64 {
		if b, err := hex.DecodeString(s); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err == nil && len(b) == 32 {
		return b, nil
	}
	return nil, fmt.Errorf("key must be base64-encoded 32 bytes or 64 hex chars")
}

func encryptToken(plain string) ([]byte, error) {
	block, err := aes.NewCipher(cfg.TokenEncKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, []byte(plain), nil), nil
}

func decryptToken(enc []byte) (string, error) {
	block, err := aes.NewCipher(cfg.TokenEncKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(enc) < gcm.NonceSize() {
		return "", fmt.Errorf("ciphertext too short")
	}
	nonce, ct := enc[:gcm.NonceSize()], enc[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// ---- SQLite ----

var schemaStmts = []string{
	`CREATE TABLE IF NOT EXISTS pages(page_id TEXT PRIMARY KEY, name TEXT, category TEXT, followers INTEGER, picture_url TEXT, token_encrypted BLOB, token_last4 TEXT, permissions_json TEXT, last_checked_at TEXT, created_at TEXT)`,
	`CREATE TABLE IF NOT EXISTS messages(id INTEGER PRIMARY KEY AUTOINCREMENT, page_id TEXT, conversation_id TEXT, message_id TEXT UNIQUE, sender_psid TEXT, sender_name TEXT, direction TEXT, text TEXT, created_time TEXT)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS idx_messages_message_id ON messages(message_id)`,
	`CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY, value TEXT)`,
	`CREATE TABLE IF NOT EXISTS conversations(conversation_id TEXT PRIMARY KEY, page_id TEXT, participant_name TEXT, participant_psid TEXT, updated_time TEXT, message_count INTEGER)`,
}

func initDB(path string) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("create db dir: %w", err)
		}
	}
	_, statErr := os.Stat(path)
	isNew := os.IsNotExist(statErr)
	sqldb, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)")
	if err != nil {
		return err
	}
	sqldb.SetMaxOpenConns(1)
	if err := sqldb.Ping(); err != nil {
		sqldb.Close()
		return err
	}
	for _, stmt := range schemaStmts {
		if _, err := sqldb.Exec(stmt); err != nil {
			sqldb.Close()
			return fmt.Errorf("schema: %w", err)
		}
	}
	if isNew {
		// Token material lives in this file: restrict it on creation.
		_ = os.Chmod(path, 0600)
	}
	db = sqldb
	return nil
}

func utcNow() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// ---- stored pages ----

type permInfo struct {
	Name    string `json:"name"`
	Granted bool   `json:"granted"`
}

type storedPage struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Category    string     `json:"category"`
	Followers   int        `json:"followers"`
	Picture     string     `json:"picture_url"`
	TokenLast4  string     `json:"token_last4"`
	Permissions []permInfo `json:"permissions"`
	LastChecked string     `json:"last_checked_at"`
}

func parsePermissionsJSON(raw string) []permInfo {
	if raw == "" {
		return []permInfo{}
	}
	var p []permInfo
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return []permInfo{}
	}
	if p == nil {
		return []permInfo{}
	}
	return p
}

func upsertPage(v pageValidation, token string) error {
	permsJSON, _ := json.Marshal(v.Permissions)
	if permsJSON == nil {
		permsJSON = []byte("[]")
	}
	last4 := ""
	if len(token) >= 4 {
		last4 = token[len(token)-4:]
	}
	now := utcNow()
	_, err := db.Exec(`INSERT INTO pages(page_id, name, category, followers, picture_url, token_encrypted, token_last4, permissions_json, last_checked_at, created_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(page_id) DO UPDATE SET name=excluded.name, category=excluded.category, followers=excluded.followers, picture_url=excluded.picture_url, token_encrypted=excluded.token_encrypted, token_last4=excluded.token_last4, permissions_json=excluded.permissions_json, last_checked_at=excluded.last_checked_at`,
		v.Page.ID, v.Page.Name, v.Page.Category, v.Page.Followers, v.Page.Picture, mustEncrypt(token), last4, string(permsJSON), now, now)
	return err
}

// mustEncrypt encrypts a token for storage; on failure it returns nil so
// the caller sees the DB error instead of storing a bad value.
func mustEncrypt(token string) []byte {
	enc, err := encryptToken(token)
	if err != nil {
		log.Print("token encryption failed")
		return nil
	}
	return enc
}

func listStoredPages() ([]storedPage, error) {
	rows, err := db.Query(`SELECT page_id, name, COALESCE(category,''), COALESCE(followers,0), COALESCE(picture_url,''), COALESCE(token_last4,''), COALESCE(permissions_json,''), COALESCE(last_checked_at,'') FROM pages ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pages := []storedPage{}
	for rows.Next() {
		var p storedPage
		var permsRaw string
		if err := rows.Scan(&p.ID, &p.Name, &p.Category, &p.Followers, &p.Picture, &p.TokenLast4, &permsRaw, &p.LastChecked); err != nil {
			return nil, err
		}
		p.Permissions = parsePermissionsJSON(permsRaw)
		pages = append(pages, p)
	}
	return pages, rows.Err()
}

func deleteStoredPage(pageID string) error {
	if _, err := db.Exec(`DELETE FROM messages WHERE page_id = ?`, pageID); err != nil {
		return err
	}
	if _, err := db.Exec(`DELETE FROM conversations WHERE page_id = ?`, pageID); err != nil {
		return err
	}
	_, err := db.Exec(`DELETE FROM pages WHERE page_id = ?`, pageID)
	return err
}

// getPageToken decrypts the stored token for a page, falling back to the
// env token only when the requested page is the configured default page
// and no DB row exists for it.
func getPageToken(pageID string) (string, error) {
	if db != nil {
		var enc []byte
		err := db.QueryRow(`SELECT token_encrypted FROM pages WHERE page_id = ?`, pageID).Scan(&enc)
		if err == nil {
			return decryptToken(enc)
		}
		if err != sql.ErrNoRows {
			log.Printf("page token lookup failed for page %s: %v", pageID, err)
		}
	}
	if pageID == cfg.PageID && cfg.PageToken != "" {
		return cfg.PageToken, nil
	}
	return "", fmt.Errorf("no token for page")
}

// ---- settings ----

func getSetting(key string) (string, bool) {
	var v string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if err != nil {
		return "", false
	}
	return v, true
}

func setSetting(key, value string) error {
	_, err := db.Exec(`INSERT INTO settings(key, value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// ---- conversations / messages storage ----

type convInfo struct {
	ConversationID  string `json:"conversation_id"`
	ParticipantName string `json:"participant_name"`
	ParticipantPSID string `json:"participant_psid"`
	UpdatedTime     string `json:"updated_time"`
	MessageCount    int    `json:"message_count"`
}

type messageInfo struct {
	MessageID  string `json:"message_id"`
	SenderPSID string `json:"sender_psid"`
	SenderName string `json:"sender_name"`
	Direction  string `json:"direction"`
	Text       string `json:"text"`
	Created    string `json:"created_time"`
}

func upsertConversation(c convInfo, pageID string) error {
	_, err := db.Exec(`INSERT INTO conversations(conversation_id, page_id, participant_name, participant_psid, updated_time, message_count) VALUES(?,?,?,?,?,?) ON CONFLICT(conversation_id) DO UPDATE SET page_id=excluded.page_id, participant_name=excluded.participant_name, participant_psid=excluded.participant_psid, updated_time=excluded.updated_time, message_count=excluded.message_count`,
		c.ConversationID, pageID, c.ParticipantName, c.ParticipantPSID, c.UpdatedTime, c.MessageCount)
	return err
}

// bumpConversation records one new inbound webhook message on a thread,
// creating the thread row if needed. It never overwrites a known name.
func bumpConversation(pageID, convID, psid, updated string) error {
	_, err := db.Exec(`INSERT INTO conversations(conversation_id, page_id, participant_name, participant_psid, updated_time, message_count) VALUES(?,?, '', ?,?,1) ON CONFLICT(conversation_id) DO UPDATE SET updated_time=excluded.updated_time, message_count=conversations.message_count+1`,
		convID, pageID, psid, updated)
	return err
}

func listStoredConversations(pageID string) ([]convInfo, error) {
	rows, err := db.Query(`SELECT conversation_id, COALESCE(participant_name,''), COALESCE(participant_psid,''), COALESCE(updated_time,''), COALESCE(message_count,0) FROM conversations WHERE page_id = ? ORDER BY updated_time DESC`, pageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []convInfo{}
	for rows.Next() {
		var c convInfo
		if err := rows.Scan(&c.ConversationID, &c.ParticipantName, &c.ParticipantPSID, &c.UpdatedTime, &c.MessageCount); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// insertMessage stores a message; it reports whether the row was new.
func insertMessage(pageID, convID string, m messageInfo) (bool, error) {
	res, err := db.Exec(`INSERT OR IGNORE INTO messages(page_id, conversation_id, message_id, sender_psid, sender_name, direction, text, created_time) VALUES(?,?,?,?,?,?,?,?)`,
		pageID, convID, m.MessageID, m.SenderPSID, m.SenderName, m.Direction, m.Text, m.Created)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func listStoredMessages(pageID, convID string) ([]messageInfo, error) {
	rows, err := db.Query(`SELECT message_id, COALESCE(sender_psid,''), COALESCE(sender_name,''), COALESCE(direction,''), COALESCE(text,''), COALESCE(created_time,'') FROM messages WHERE page_id = ? AND conversation_id = ? ORDER BY created_time ASC, id ASC`, pageID, convID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []messageInfo{}
	for rows.Next() {
		var m messageInfo
		if err := rows.Scan(&m.MessageID, &m.SenderPSID, &m.SenderName, &m.Direction, &m.Text, &m.Created); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ---- Graph API (server-side only) ----

func graphRequestToken(token, method, path string, form url.Values) (int, []byte, error) {
	if token == "" {
		return 0, nil, fmt.Errorf("page token not configured")
	}
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, graphBase+path, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

// graphError extracts only the error code (never the message/token) for logging.
func graphErrorCode(data []byte) string {
	var e struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error.Code != 0 {
		return strconv.Itoa(e.Error.Code)
	}
	return "unknown"
}

// graphGet performs a Graph GET with no Authorization header (used for
// /debug_token, whose access token travels as a query parameter).
func graphGet(path string) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodGet, graphBase+path, nil)
	if err != nil {
		return 0, nil, err
	}
	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

type graphAPIError struct {
	Code     int    `json:"code"`
	Subcode  int    `json:"error_subcode"`
	Message  string `json:"message"`
	Type     string `json:"type"`
}

// graphErrorText renders a Graph error for logs and for specific client
// errors: "code 10 (subcode 0): <message>". The message never contains
// the token, so it is safe to log and to return to the admin.
func graphErrorText(data []byte) string {
	ge := parseGraphError(data)
	if ge.Code == 0 && ge.Message == "" {
		return "unknown Graph error"
	}
	if ge.Subcode != 0 {
		return fmt.Sprintf("code %d (subcode %d): %s", ge.Code, ge.Subcode, ge.Message)
	}
	return fmt.Sprintf("code %d: %s", ge.Code, ge.Message)
}

// specificGraphErr maps a Graph failure to a specific, actionable client
// message instead of a generic "Try again later". action is e.g. "load
// posts" or "send the message".
func specificGraphErr(action string, status int, data []byte) string {
	ge := parseGraphError(data)
	if ge.Code == 190 {
		return "Page token expired or invalid — generate a new never-expiring Page token and add it in Add New Page."
	}
	if ge.Code == 10 {
		mentioned := mentionedPermissions(ge.Message)
		for _, p := range mentioned {
			if p == "pages_read_user_content" {
				return "Meta refused to " + action + " (code 10): this needs the 'pages_read_user_content' permission, which this token does not have."
			}
		}
		if len(mentioned) > 0 {
			return "Meta refused to " + action + " (code 10): " + ge.Message + " — this permission is Standard Access only until App Review grants Advanced Access."
		}
		return "Meta refused to " + action + " (code 10): " + ge.Message
	}
	if ge.Message != "" {
		return "Meta refused to " + action + " (" + graphErrorText(data) + ")."
	}
	return "Could not " + action + ". Try again later."
}

// parseGraphError extracts code + message from a Graph error body.
// The message never contains the token, so permission names in it may
// be logged; the token itself is never logged anywhere.
func parseGraphError(data []byte) graphAPIError {
	var e struct {
		Error graphAPIError `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil {
		return e.Error
	}
	return graphAPIError{}
}

var permNameRe = regexp.MustCompile(`'([a-z_]+)'`)

// mentionedPermissions returns the permission names quoted in a Graph
// error message, e.g. 'pages_read_engagement'.
func mentionedPermissions(msg string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, m := range permNameRe.FindAllStringSubmatch(msg, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

var errInvalidToken = fmt.Errorf("invalid token")

// debugTokenResult is the outcome of a /debug_token call.
// Type is "PAGE" for a Page token, "USER" for a user / System User token.
// For a Page token, ProfileID is the Page ID; UserID is NOT the Page ID
// (it is the id of the user/system user that owns the token — using it
// as the Page ID once produced "Unknown Page (ID: 122099152509571481)").
type debugTokenResult struct {
	Valid     bool
	Scopes    []string
	UserID    string
	ProfileID string
	AppID     string
	Type      string
	ExpiresAt int64
}

// debugToken checks a token via /debug_token, which does NOT require
// pages_read_engagement on the token itself — unlike /me. It is the
// primary validation source. Access token order: app_id|app_secret
// when configured, otherwise the submitted token itself (self-debug).
func debugToken(token string) (debugTokenResult, bool, error) {
	var out debugTokenResult
	accessTokens := []string{}
	if cfg.AppID != "" && cfg.AppSecret != "" {
		accessTokens = append(accessTokens, cfg.AppID+"|"+cfg.AppSecret)
	}
	accessTokens = append(accessTokens, token)
	var lastErr error
	for _, at := range accessTokens {
		path := "/debug_token?input_token=" + url.QueryEscape(token) + "&access_token=" + url.QueryEscape(at)
		status, data, err := graphGet(path)
		if err != nil {
			lastErr = err
			continue
		}
		if status != http.StatusOK {
			ge := parseGraphError(data)
			log.Printf("validate debug_token status %d code %d", status, ge.Code)
			if ge.Code == 190 {
				return out, true, nil
			}
			lastErr = fmt.Errorf("debug_token status %d", status)
			continue
		}
		var dt struct {
			Data struct {
				AppID     string   `json:"app_id"`
				Type      string   `json:"type"`
				IsValid   bool     `json:"is_valid"`
				Scopes    []string `json:"scopes"`
				UserID    string   `json:"user_id"`
				ProfileID string   `json:"profile_id"`
				ExpiresAt int64    `json:"expires_at"`
			} `json:"data"`
		}
		if err := json.Unmarshal(data, &dt); err != nil || dt.Data.AppID == "" {
			lastErr = fmt.Errorf("debug_token parse failed")
			continue
		}
		if !dt.Data.IsValid {
			return out, true, nil
		}
		out.Valid = true
		out.Scopes = dt.Data.Scopes
		out.UserID = dt.Data.UserID
		out.ProfileID = dt.Data.ProfileID
		out.AppID = dt.Data.AppID
		out.Type = dt.Data.Type
		out.ExpiresAt = dt.Data.ExpiresAt
		return out, false, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("debug_token failed")
	}
	return out, false, lastErr
}

func buildValidation(page pageInfo, granted map[string]bool) pageValidation {
	out := pageValidation{Page: page}
	out.Permissions = make([]permInfo, 0, len(requiredPermissions))
	out.Missing = []string{}
	for _, name := range requiredPermissions {
		ok := granted[name]
		out.Permissions = append(out.Permissions, permInfo{Name: name, Granted: ok})
		if !ok {
			out.Missing = append(out.Missing, name)
		}
	}
	out.CanSave = true
	for _, name := range criticalPermissions {
		if !granted[name] {
			out.CanSave = false
			break
		}
	}
	return out
}

// ---- token validation ----

var requiredPermissions = []string{
	"pages_show_list",
	"pages_read_engagement",
	"pages_manage_posts",
	"pages_messaging",
	"pages_manage_metadata",
	"business_management",
	"public_profile",
}

var criticalPermissions = []string{
	"pages_read_engagement",
	"pages_manage_posts",
	"pages_messaging",
}

type pageInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Followers int    `json:"followers"`
	Picture   string `json:"picture_url"`
}

type pageValidation struct {
	Page        pageInfo   `json:"page"`
	Permissions []permInfo `json:"permissions"`
	Missing     []string   `json:"missing"`
	CanSave     bool       `json:"can_save"`
	// EffectiveToken is the Page token to actually save: the submitted
	// token, or — when the submitted token was a user/System User token —
	// the Page token obtained for it via /me/accounts. Never serialised.
	EffectiveToken string `json:"-"`
}

var errNotPageToken = fmt.Errorf("not a page token")

// exchangeUserTokenForPage exchanges a user / System User token for the
// Page token of the configured Page via GET /me/accounts. Returns the
// Page token, Page ID and Page name. For a Page token this endpoint does
// not exist, so it is only called for non-PAGE debug_token types.
func exchangeUserTokenForPage(token string) (string, string, string, error) {
	status, data, err := graphRequestToken(token, http.MethodGet, "/me/accounts?fields=id,name,category,access_token&limit=50", nil)
	if err != nil {
		return "", "", "", err
	}
	if status != http.StatusOK {
		ge := parseGraphError(data)
		log.Printf("exchange /me/accounts status %d code %d message %s", status, ge.Code, ge.Message)
		return "", "", "", fmt.Errorf("me/accounts status %d", status)
	}
	var g struct {
		Data []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Category string `json:"category"`
			Token    string `json:"access_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &g); err != nil || len(g.Data) == 0 {
		return "", "", "", fmt.Errorf("no pages in me/accounts")
	}
	for _, p := range g.Data {
		if p.ID == cfg.PageID && p.Token != "" {
			return p.Token, p.ID, p.Name, nil
		}
	}
	if g.Data[0].Token != "" {
		return g.Data[0].Token, g.Data[0].ID, g.Data[0].Name, nil
	}
	return "", "", "", fmt.Errorf("no page token in me/accounts")
}

// validTokenFormat enforces the token shape before any Graph call:
// 50-500 chars, printable ASCII, no spaces.
func validTokenFormat(t string) bool {
	if len(t) < 50 || len(t) > 500 {
		return false
	}
	for _, r := range t {
		if r <= 0x20 || r > 0x7e {
			return false
		}
	}
	return true
}

// validateTokenLive checks a Page token against Graph.
//
// debug_token is PRIMARY: it returns scopes + user_id (the Page ID for
// a Page token) without requiring pages_read_engagement on the token
// itself. /me is best-effort enrichment only — if it fails with code
// 100 (the token lacks pages_read_engagement) the validation still
// succeeds from debug_token and that permission is reported missing.
// /me/permissions is only used as a fallback for User tokens.
// Returns (validation, nil) whenever the token is valid but permissions
// are missing (CanSave=false) — callers must return that as 200 so the
// frontend can show WHICH permissions are missing. errInvalidToken is
// returned only for genuinely invalid/expired tokens; other errors are
// transport failures.
func validateTokenLive(token string) (pageValidation, error) {
	var out pageValidation
	granted := map[string]bool{}
	pageID := ""
	pageName, category, picture := "", "", ""
	followers := 0
	out.EffectiveToken = token

	dt, invalid, dtErr := debugToken(token)
	if invalid {
		log.Print("validate debug_token: token is not valid")
		return out, errInvalidToken
	}
	debugOK := dtErr == nil && dt.Valid
	if debugOK {
		if cfg.AppID != "" && dt.AppID != "" && dt.AppID != cfg.AppID {
			log.Print("validate debug_token: token belongs to a different app")
			return out, errInvalidToken
		}
		// A System User / user token is NOT a Page token: debug_token
		// type is "USER" and user_id is the system-user id, not a Page
		// id. Exchange it for the Page token via /me/accounts instead
		// of ever presenting that id as a Page.
		if dt.Type != "" && dt.Type != "PAGE" {
			pageTok, pid, pname, err := exchangeUserTokenForPage(token)
			if err != nil {
				log.Printf("validate: submitted token is type %s, not a Page token; exchange failed: %v", dt.Type, err)
				return out, errNotPageToken
			}
			log.Printf("validate: exchanged %s token for Page %s", dt.Type, pid)
			token = pageTok
			out.EffectiveToken = pageTok
			pageName = pname
			dt2, invalid2, dtErr2 := debugToken(pageTok)
			if invalid2 {
				return out, errInvalidToken
			}
			dt, dtErr = dt2, dtErr2
			debugOK = dtErr == nil && dt.Valid
			if !debugOK {
				return out, fmt.Errorf("debug_token failed for exchanged page token")
			}
		}
		for _, s := range dt.Scopes {
			granted[s] = true
		}
		// For a Page token, profile_id is the Page ID; user_id is the
		// owning user/system user and must NOT be used as the Page ID.
		if dt.ProfileID != "" {
			pageID = dt.ProfileID
		} else {
			pageID = dt.UserID
		}
	} else if dtErr != nil {
		log.Printf("validate debug_token unavailable: %v", dtErr)
	}

	// /me: best effort only. Never fails the whole validation.
	meOK := false
	meStatus, meData, meErr := graphRequestToken(token, http.MethodGet, "/me?fields=id,name,category,fan_count,picture{url}", nil)
	mentioned := []string{}
	if meErr != nil {
		log.Printf("validate /me request failed: %v", meErr)
	} else if meStatus != http.StatusOK {
		ge := parseGraphError(meData)
		log.Printf("validate /me status %d code %d subcode %d message %s mentioned=%v", meStatus, ge.Code, ge.Subcode, ge.Message, mentionedPermissions(ge.Message))
		mentioned = mentionedPermissions(ge.Message)
		if ge.Code == 190 {
			return out, errInvalidToken
		}
	} else {
		var g struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Category string `json:"category"`
			FanCount int    `json:"fan_count"`
			Picture  struct {
				Data struct {
					URL string `json:"url"`
				} `json:"data"`
			} `json:"picture"`
		}
		if err := json.Unmarshal(meData, &g); err == nil && g.ID != "" {
			meOK = true
			pageID = g.ID
			pageName, category, picture, followers = g.Name, g.Category, g.Picture.Data.URL, g.FanCount
		} else {
			log.Print("validate /me response parse failed")
		}
	}

	if debugOK {
		if pageName == "" && pageID != "" && pageID == cfg.PageID {
			pageName = cfg.PageName
		}
		v := buildValidation(pageInfo{ID: pageID, Name: pageName, Category: category, Followers: followers, Picture: picture}, granted)
		v.EffectiveToken = out.EffectiveToken
		return v, nil
	}

	// No debug_token result. If /me worked, this may be a User token:
	// try /me/permissions (which does not exist for Page tokens).
	if meOK {
		if st, d, err := graphRequestToken(token, http.MethodGet, "/me/permissions", nil); err == nil && st == http.StatusOK {
			var gp struct {
				Data []struct {
					Permission string `json:"permission"`
					Status     string `json:"status"`
				} `json:"data"`
			}
			if json.Unmarshal(d, &gp) == nil {
				for _, p := range gp.Data {
					if p.Status == "granted" {
						granted[p.Permission] = true
					}
				}
			}
		} else {
			log.Printf("validate /me/permissions failed status %d err %v", st, err)
		}
		v := buildValidation(pageInfo{ID: pageID, Name: pageName, Category: category, Followers: followers, Picture: picture}, granted)
		v.EffectiveToken = out.EffectiveToken
		return v, nil
	}

	// Both debug_token and /me failed. If /me failed with a Graph 400
	// (not a transport error), the token reached Graph and was rejected
	// for a permission reason — report that instead of a generic 502.
	// The scopes are unconfirmed, so all required permissions are
	// shown as missing; the ones named in the Graph error are the
	// certain ones. This is the old-token case: it lacks
	// pages_read_engagement, so /me can never succeed for it.
	if meErr == nil && meStatus != 0 {
		_ = mentioned
		return buildValidation(pageInfo{ID: "", Name: ""}, map[string]bool{}), nil
	}
	return out, fmt.Errorf("graph request failed")
}

func decodeTokenBody(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid request.")
		return "", false
	}
	if !validTokenFormat(in.Token) {
		writeErr(w, http.StatusBadRequest, "Invalid Page token format.")
		return "", false
	}
	return in.Token, true
}

// ---- API handlers ----

func handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	if !loginAllowed(clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "Too many sign-in attempts. Try again later.")
		return
	}
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid request.")
		return
	}
	in.Email = strings.TrimSpace(strings.ToLower(in.Email))
	if cfg.AdminEmail == "" || cfg.AdminPassHash == "" {
		log.Print("login attempted but admin credentials are not configured")
		writeErr(w, http.StatusServiceUnavailable, "Sign-in is not configured yet.")
		return
	}
	emailOK := subtle.ConstantTimeCompare([]byte(in.Email), []byte(strings.ToLower(cfg.AdminEmail))) == 1
	passOK := bcrypt.CompareHashAndPassword([]byte(cfg.AdminPassHash), []byte(in.Password)) == nil
	if !emailOK || !passOK {
		writeErr(w, http.StatusUnauthorized, "Email or password is incorrect.")
		return
	}
	createSession(w, in.Email)
	writeJSON(w, http.StatusOK, map[string]string{"email": in.Email})
}

func handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	clearSession(w, r)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func handleMe(w http.ResponseWriter, r *http.Request) {
	email, _ := authedEmail(r)
	writeJSON(w, http.StatusOK, map[string]string{"email": email})
}

// handlePagesList returns stored pages; on first run it seeds from the env
// token when one is set and validates. An empty list is a normal result.
func handlePagesList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	pages, err := listStoredPages()
	if err != nil {
		log.Printf("list pages failed: %v", err)
		writeErr(w, http.StatusBadGateway, "Could not load Pages. Try again later.")
		return
	}
	if len(pages) == 0 && cfg.PageToken != "" {
		if v, err := validateTokenLive(cfg.PageToken); err == nil && v.CanSave {
			if err := upsertPage(v, cfg.PageToken); err != nil {
				log.Printf("seed page from env token failed: %v", err)
			} else {
				log.Printf("seeded page %s from env token", v.Page.ID)
				if seeded, err := listStoredPages(); err == nil {
					pages = seeded
				}
			}
		} else if err != nil {
			log.Printf("seed page from env token failed: %v", err)
		} else {
			log.Printf("seed page from env token refused: missing critical permissions")
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"pages": pages})
}

func handleValidatePage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	token, ok := decodeTokenBody(w, r)
	if !ok {
		return
	}
	v, err := validateTokenLive(token)
	if err != nil {
		if err == errInvalidToken {
			writeErr(w, http.StatusBadRequest, "This Page token is invalid or expired.")
			return
		}
		if err == errNotPageToken {
			writeErr(w, http.StatusBadRequest, "This is a System User token, not a Page token — generate a Page token for E-commerce Myanmar in Graph API Explorer (Meta App: SarPyan, User or Page: E-commerce Myanmar) and paste that instead.")
			return
		}
		writeErr(w, http.StatusBadGateway, "Could not validate the Page token. Try again later.")
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func handleAddPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	token, ok := decodeTokenBody(w, r)
	if !ok {
		return
	}
	v, err := validateTokenLive(token)
	if err != nil {
		if err == errInvalidToken {
			writeErr(w, http.StatusBadRequest, "This Page token is invalid or expired.")
			return
		}
		if err == errNotPageToken {
			writeErr(w, http.StatusBadRequest, "This is a System User token, not a Page token — generate a Page token for E-commerce Myanmar in Graph API Explorer (Meta App: SarPyan, User or Page: E-commerce Myanmar) and paste that instead.")
			return
		}
		writeErr(w, http.StatusBadGateway, "Could not validate the Page token. Try again later.")
		return
	}
	// If the submitted token was a user/System User token, save the
	// Page token obtained for it via /me/accounts, not the submitted one.
	if v.EffectiveToken != "" {
		token = v.EffectiveToken
	}
	if !v.CanSave {
		missing := []string{}
		for _, name := range criticalPermissions {
			found := false
			for _, m := range v.Missing {
				if m == name {
					found = true
					break
				}
			}
			if found {
				missing = append(missing, name)
			}
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Missing required permissions.", "missing": missing})
		return
	}
	if err := upsertPage(v, token); err != nil {
		log.Printf("save page failed: %v", err)
		writeErr(w, http.StatusBadGateway, "Could not save the Page. Try again later.")
		return
	}
	last4 := ""
	if len(token) >= 4 {
		last4 = token[len(token)-4:]
	}
	writeJSON(w, http.StatusCreated, storedPage{
		ID: v.Page.ID, Name: v.Page.Name, Category: v.Page.Category,
		Followers: v.Page.Followers, Picture: v.Page.Picture,
		TokenLast4: last4, Permissions: v.Permissions, LastChecked: utcNow(),
	})
}

func handleDeletePage(w http.ResponseWriter, r *http.Request, pageID string) {
	if r.Method != http.MethodDelete {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	if err := deleteStoredPage(pageID); err != nil {
		log.Printf("delete page %s failed: %v", pageID, err)
		writeErr(w, http.StatusBadGateway, "Could not delete the Page. Try again later.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// recheckPagePermissions decrypts the stored token, re-validates it live,
// and refreshes the stored permissions. Shared by GET and recheck POST.
func recheckPagePermissions(w http.ResponseWriter, pageID string) {
	token, err := getPageToken(pageID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Unknown Page.")
		return
	}
	v, err := validateTokenLive(token)
	if err != nil {
		if err == errInvalidToken {
			writeErr(w, http.StatusBadRequest, "This Page token is invalid or expired.")
			return
		}
		writeErr(w, http.StatusBadGateway, "Could not check permissions. Try again later.")
		return
	}
	if err := upsertPage(v, token); err != nil {
		log.Printf("refresh page %s permissions failed: %v", pageID, err)
	}
	writeJSON(w, http.StatusOK, v)
}

func handlePagePermissions(w http.ResponseWriter, r *http.Request, pageID string) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	recheckPagePermissions(w, pageID)
}

func handlePagePermissionsRecheck(w http.ResponseWriter, r *http.Request, pageID string) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	recheckPagePermissions(w, pageID)
}

// ---- AI prompts (settings) ----

func handlePrompts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		fb, _ := getSetting("facebook_prompt")
		ms, _ := getSetting("messenger_prompt")
		writeJSON(w, http.StatusOK, map[string]string{"facebook_prompt": fb, "messenger_prompt": ms})
	case http.MethodPut:
		var in struct {
			FacebookPrompt  string `json:"facebook_prompt"`
			MessengerPrompt string `json:"messenger_prompt"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "Invalid request.")
			return
		}
		if len(in.FacebookPrompt) > 8000 || len(in.MessengerPrompt) > 8000 {
			writeErr(w, http.StatusBadRequest, "Each prompt must be at most 8000 characters.")
			return
		}
		if err := setSetting("facebook_prompt", in.FacebookPrompt); err != nil {
			log.Printf("save facebook_prompt failed: %v", err)
			writeErr(w, http.StatusBadGateway, "Could not save prompts. Try again later.")
			return
		}
		if err := setSetting("messenger_prompt", in.MessengerPrompt); err != nil {
			log.Printf("save messenger_prompt failed: %v", err)
			writeErr(w, http.StatusBadGateway, "Could not save prompts. Try again later.")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"facebook_prompt": in.FacebookPrompt, "messenger_prompt": in.MessengerPrompt,
			"facebook_prompt_length": len(in.FacebookPrompt), "messenger_prompt_length": len(in.MessengerPrompt),
		})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
	}
}

// ---- posts (existing behaviour, token now from storage) ----

type postInfo struct {
	ID        string `json:"id"`
	Message   string `json:"message"`
	Created   string `json:"created_time"`
	Permalink string `json:"permalink_url"`
	Picture   string `json:"picture_url"`
	Likes     int    `json:"likes"`
	Comments  int    `json:"comments"`
	Shares    int    `json:"shares"`
	Reactions int    `json:"reactions"`
}

func parsePost(raw json.RawMessage) postInfo {
	var g struct {
		ID        string `json:"id"`
		Message   string `json:"message"`
		Created   string `json:"created_time"`
		Permalink string `json:"permalink_url"`
		Picture   string `json:"full_picture"`
		Likes     struct {
			Summary struct {
				Total int `json:"total_count"`
			} `json:"summary"`
		} `json:"likes"`
		Comments struct {
			Summary struct {
				Total int `json:"total_count"`
			} `json:"summary"`
		} `json:"comments"`
		Shares struct {
			Count int `json:"count"`
		} `json:"shares"`
		Reactions struct {
			Summary struct {
				Total int `json:"total_count"`
			} `json:"summary"`
		} `json:"reactions"`
	}
	_ = json.Unmarshal(raw, &g)
	return postInfo{
		ID: g.ID, Message: g.Message, Created: g.Created, Permalink: g.Permalink,
		Picture: g.Picture, Likes: g.Likes.Summary.Total, Comments: g.Comments.Summary.Total,
		Shares: g.Shares.Count, Reactions: g.Reactions.Summary.Total,
	}
}

// postSafeFields are the /posts fields that work with the token as it
// stands today (Standard Access pages_read_engagement). Verified live
// 2026-12-04: id/message/created_time/permalink_url/full_picture/shares
// return 200, while likes/comments/reactions sub-edges return 400 code 10:
// likes needs pages_read_engagement at Advanced Access, and
// comments/reactions need pages_read_user_content, which this token does
// not have (it was removed from the App Review submission). Requesting
// those edges in the main list call used to fail the whole list, so
// engagement is now fetched best-effort separately (see handlePosts).
const postSafeFields = "id,message,created_time,permalink_url,full_picture,shares"
const postEngagementFields = "id,likes.summary(true),comments.summary(true),reactions.summary(true)"

func handlePosts(w http.ResponseWriter, r *http.Request, pageID string) {
	token, err := getPageToken(pageID)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "Facebook Page is not connected yet.")
		return
	}
	if r.Method == http.MethodGet {
		status, data, err := graphRequestToken(token, http.MethodGet, "/"+pageID+"/posts?fields="+url.QueryEscape(postSafeFields)+"&limit=25", nil)
		if err != nil {
			log.Printf("graph posts request failed: %v", err)
			writeErr(w, http.StatusBadGateway, "Could not load posts — Meta did not respond. Try again later.")
			return
		}
		if status != http.StatusOK {
			log.Printf("graph posts request status %d %s", status, graphErrorText(data))
			writeErr(w, http.StatusBadGateway, specificGraphErr("load posts", status, data))
			return
		}
		var g struct {
			Data []json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(data, &g); err != nil {
			writeErr(w, http.StatusBadGateway, "Could not load posts — Meta returned an unreadable response.")
			return
		}
		posts := make([]postInfo, 0, len(g.Data))
		for _, raw := range g.Data {
			posts = append(posts, parsePost(raw))
		}
		// Engagement counts, best effort only: a second call with the
		// likes/comments/reactions edges. If Meta refuses it (code 10:
		// Advanced Access for pages_read_engagement, or
		// pages_read_user_content for comments/reactions), the list
		// still returns — with counts left at 0 and a note — instead
		// of failing the whole page.
		note := ""
		engStatus, engData, engErr := graphRequestToken(token, http.MethodGet, "/"+pageID+"/posts?fields="+url.QueryEscape(postEngagementFields)+"&limit=25", nil)
		if engErr != nil {
			log.Printf("graph posts engagement failed: %v", engErr)
			note = "Like/comment counts are unavailable right now."
		} else if engStatus != http.StatusOK {
			log.Printf("graph posts engagement status %d %s", engStatus, graphErrorText(engData))
			note = "Like/comment counts are unavailable until App Review grants Advanced Access for pages_read_engagement (likes) and pages_read_user_content (comments/reactions)."
		} else {
			var eg struct {
				Data []json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(engData, &eg); err == nil {
				byID := map[string]postInfo{}
				for _, raw := range eg.Data {
					p := parsePost(raw)
					byID[p.ID] = p
				}
				for i := range posts {
					if ep, ok := byID[posts[i].ID]; ok {
						posts[i].Likes, posts[i].Comments, posts[i].Reactions = ep.Likes, ep.Comments, ep.Reactions
					}
				}
			}
		}
		resp := map[string]any{"posts": posts}
		if note != "" {
			resp["note"] = note
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if r.Method == http.MethodPost {
		var in struct {
			Message string `json:"message"`
			Link    string `json:"link"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "Invalid request.")
			return
		}
		in.Message = strings.TrimSpace(in.Message)
		in.Link = strings.TrimSpace(in.Link)
		if in.Message == "" || len(in.Message) > 2000 {
			writeErr(w, http.StatusBadRequest, "Message must be between 1 and 2000 characters.")
			return
		}
		if !validateLink(in.Link) {
			writeErr(w, http.StatusBadRequest, "Link must be a public http or https URL.")
			return
		}
		form := url.Values{}
		form.Set("message", in.Message)
		if in.Link != "" {
			form.Set("link", in.Link)
		}
		status, data, err := graphRequestToken(token, http.MethodPost, "/"+pageID+"/feed", form)
		if err != nil {
			log.Printf("graph publish failed: %v", err)
			writeErr(w, http.StatusBadGateway, "Could not publish the post. Try again later.")
			return
		}
		if status != http.StatusOK {
			log.Printf("graph publish status %d %s", status, graphErrorText(data))
			writeErr(w, http.StatusBadGateway, specificGraphErr("publish the post", status, data))
			return
		}
		var created struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(data, &created); err != nil || created.ID == "" {
			writeErr(w, http.StatusBadGateway, "Could not publish the post. Try again later.")
			return
		}
		// Confirm the post exists by reading it back (safe fields only).
		status, data, err = graphRequestToken(token, http.MethodGet, "/"+created.ID+"?fields="+url.QueryEscape(postSafeFields), nil)
		if err != nil || status != http.StatusOK {
			log.Printf("graph read-back after publish failed status %d err %v", status, err)
			writeJSON(w, http.StatusOK, map[string]any{"post": postInfo{ID: created.ID, Message: in.Message}})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"post": parsePost(data)})
		return
	}
	writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
}

func handlePostDetail(w http.ResponseWriter, r *http.Request, pageID, postID string) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	if !validPostID(postID) {
		writeErr(w, http.StatusForbidden, "Unknown post.")
		return
	}
	token, err := getPageToken(pageID)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "Facebook Page is not connected yet.")
		return
	}
	// Post itself: safe fields only (see postSafeFields).
	status, data, err := graphRequestToken(token, http.MethodGet, "/"+postID+"?fields="+url.QueryEscape(postSafeFields), nil)
	if err != nil {
		log.Printf("graph post detail failed: %v", err)
		writeErr(w, http.StatusBadGateway, "Could not load the post — Meta did not respond. Try again later.")
		return
	}
	if status != http.StatusOK {
		log.Printf("graph post detail status %d %s", status, graphErrorText(data))
		writeErr(w, http.StatusBadGateway, specificGraphErr("load the post", status, data))
		return
	}
	post := parsePost(data)
	// Comments, best effort only, with correct Graph syntax
	// (comments.limit(20){...} — the old "comments{...}.limit(20)" is
	// a syntax error, code 2500). Comments need
	// pages_read_user_content, which this token does not have, so a
	// code-10 refusal here must not fail the whole detail view.
	commentNote := ""
	cStatus, cData, cErr := graphRequestToken(token, http.MethodGet, "/"+postID+"?fields="+url.QueryEscape("comments.limit(20){from{name},message,created_time}"), nil)
	if cErr != nil {
		log.Printf("graph post comments failed: %v", cErr)
		commentNote = "Comments are unavailable right now."
	} else if cStatus != http.StatusOK {
		log.Printf("graph post comments status %d %s", cStatus, graphErrorText(cData))
		commentNote = "Comments need the 'pages_read_user_content' permission, which this token does not have."
	} else {
		data = cData
	}
	_ = cStatus
	var g struct {
		Comments struct {
			Data []struct {
				From struct {
					Name string `json:"name"`
				} `json:"from"`
				Message string `json:"message"`
				Created string `json:"created_time"`
			} `json:"data"`
		} `json:"comments"`
	}
	_ = json.Unmarshal(data, &g)
	type comment struct {
		Name    string `json:"name"`
		Message string `json:"message"`
		Created string `json:"created_time"`
	}
	comments := make([]comment, 0, len(g.Comments.Data))
	for _, c := range g.Comments.Data {
		comments = append(comments, comment{Name: c.From.Name, Message: c.Message, Created: c.Created})
	}
	resp := map[string]any{"post": post, "comments": comments}
	if commentNote != "" {
		resp["note"] = commentNote
	}
	writeJSON(w, http.StatusOK, resp)
}

// ---- Messenger ----

func handleConversations(w http.ResponseWriter, r *http.Request, pageID string) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	stored, _ := listStoredConversations(pageID)
	token, err := getPageToken(pageID)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"conversations": stored,
			"note":          "Live conversation list unavailable; showing stored conversations.",
		})
		return
	}
	status, data, err := graphRequestToken(token, http.MethodGet, "/"+pageID+"/conversations?fields=id,participants,updated_time,message_count,link&limit=25", nil)
	if err != nil || status != http.StatusOK {
		if err != nil {
			log.Printf("graph conversations request failed: %v", err)
		} else {
			log.Printf("graph conversations request status %d %s", status, graphErrorText(data))
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"conversations": stored,
			"note":          "Live conversation list unavailable; showing stored conversations.",
		})
		return
	}
	var g struct {
		Data []struct {
			ID           string `json:"id"`
			UpdatedTime  string `json:"updated_time"`
			MessageCount int    `json:"message_count"`
			Participants struct {
				Data []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"data"`
			} `json:"participants"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &g); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"conversations": stored,
			"note":          "Live conversation list unavailable; showing stored conversations.",
		})
		return
	}
	convs := make([]convInfo, 0, len(g.Data))
	for _, c := range g.Data {
		name, psid := "", ""
		for _, p := range c.Participants.Data {
			if p.ID != pageID {
				name, psid = p.Name, p.ID
				break
			}
		}
		if psid == "" && len(c.Participants.Data) > 0 {
			name, psid = c.Participants.Data[0].Name, c.Participants.Data[0].ID
		}
		ci := convInfo{ConversationID: c.ID, ParticipantName: name, ParticipantPSID: psid, UpdatedTime: c.UpdatedTime, MessageCount: c.MessageCount}
		if err := upsertConversation(ci, pageID); err != nil {
			log.Printf("store conversation %s failed: %v", c.ID, err)
		}
		convs = append(convs, ci)
	}
	writeJSON(w, http.StatusOK, map[string]any{"conversations": convs})
}

func handleConversationMessages(w http.ResponseWriter, r *http.Request, pageID, convID string) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	token, err := getPageToken(pageID)
	if err == nil && !strings.HasPrefix(convID, "psid:") {
		// A psid: thread has no Graph object id, so it is served from the
		// local store only; "t_..." and numeric threads are refreshed
		// from Graph first. Field syntax is
		// messages.limit(50){...} — the old "messages{...}.limit(50)"
		// is a Graph syntax error (code 2500), so messages were never
		// fetched or stored.
		status, data, err := graphRequestToken(token, http.MethodGet, "/"+convID+"?fields="+url.QueryEscape("messages.limit(50){id,message,from,created_time}"), nil)
		if err != nil {
			log.Printf("graph conversation messages failed: %v", err)
		} else if status != http.StatusOK {
			log.Printf("graph conversation messages status %d %s", status, graphErrorText(data))
		} else {
			var g struct {
				Messages struct {
					Data []struct {
						ID      string `json:"id"`
						Message string `json:"message"`
						From    struct {
							ID   string `json:"id"`
							Name string `json:"name"`
						} `json:"from"`
						Created string `json:"created_time"`
					} `json:"data"`
				} `json:"messages"`
			}
			if json.Unmarshal(data, &g) == nil {
				for _, m := range g.Messages.Data {
					dir := "in"
					if m.From.ID == pageID {
						dir = "out"
					}
					if _, err := insertMessage(pageID, convID, messageInfo{
						MessageID: m.ID, SenderPSID: m.From.ID, SenderName: m.From.Name,
						Direction: dir, Text: m.Message, Created: m.Created,
					}); err != nil {
						log.Printf("store message %s failed: %v", m.ID, err)
					}
				}
			}
		}
	}
	msgs, err := listStoredMessages(pageID, convID)
	if err != nil {
		log.Printf("list messages failed: %v", err)
		writeErr(w, http.StatusBadGateway, "Could not load messages. Try again later.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

// graphPostJSON performs a Graph POST with a JSON body (used for
// /me/messages, which needs recipient/message as JSON objects).
func graphPostJSON(token, path string, payload any) (int, []byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequest(http.MethodPost, graphBase+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

// getConversationPSID resolves the recipient PSID for a conversation:
// "psid:<digits>" threads carry it in the id itself; "t_..." and numeric
// threads use the participant_psid stored when the conversation list
// was fetched from Graph.
func getConversationPSID(pageID, convID string) (string, error) {
	if strings.HasPrefix(convID, "psid:") {
		return strings.TrimPrefix(convID, "psid:"), nil
	}
	var psid string
	err := db.QueryRow(`SELECT participant_psid FROM conversations WHERE page_id = ? AND conversation_id = ?`, pageID, convID).Scan(&psid)
	if err != nil || psid == "" {
		return "", fmt.Errorf("unknown conversation")
	}
	return psid, nil
}

// handleSendMessage sends a reply in a Messenger conversation.
// POST /api/pages/{pageId}/conversations/{convId}/messages
// {message: 1-2000 chars}. Admin only. Sending only ever happens when
// the Page owner types it in the Dashboard — this handler never sends
// on its own. On success the outgoing message is stored locally
// (direction "out") and returned.
func handleSendMessage(w http.ResponseWriter, r *http.Request, pageID, convID string) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var in struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid request.")
		return
	}
	text := strings.TrimSpace(in.Message)
	if text == "" || len(text) > 2000 {
		writeErr(w, http.StatusBadRequest, "Message must be between 1 and 2000 characters.")
		return
	}
	psid, err := getConversationPSID(pageID, convID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Unknown conversation — open the conversation list again and pick a conversation.")
		return
	}
	token, err := getPageToken(pageID)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "Facebook Page is not connected yet.")
		return
	}
	pageName := cfg.PageName
	if pages, err := listStoredPages(); err == nil {
		for _, p := range pages {
			if p.ID == pageID && p.Name != "" {
				pageName = p.Name
			}
		}
	}
	payload := map[string]any{
		"recipient": map[string]string{"id": psid},
		"message":   map[string]string{"text": text},
	}
	status, data, err := graphPostJSON(token, "/me/messages", payload)
	if err != nil {
		log.Printf("graph send message failed: %v", err)
		writeErr(w, http.StatusBadGateway, "Could not send the message — Meta did not respond. Try again later.")
		return
	}
	if status != http.StatusOK {
		log.Printf("graph send message status %d %s", status, graphErrorText(data))
		writeErr(w, http.StatusBadGateway, specificGraphErr("send the message", status, data)+" Note: pages_messaging is Standard Access only until App Review grants Advanced Access, so replies to customers who are not app roles may be refused by Meta (code 10) until then.")
		return
	}
	var created struct {
		MessageID string `json:"message_id"`
	}
	_ = json.Unmarshal(data, &created)
	msgID := created.MessageID
	if msgID == "" {
		msgID = "local-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	msg := messageInfo{
		MessageID: msgID, SenderPSID: pageID, SenderName: pageName,
		Direction: "out", Text: text, Created: utcNow(),
	}
	if _, err := insertMessage(pageID, convID, msg); err != nil {
		log.Printf("store sent message failed: %v", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg})
}

// ---- Meta webhook (registered, NOT activated in Meta yet) ----

func handleWebhookMeta(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		q := r.URL.Query()
		challenge := q.Get("hub.challenge")
		if q.Get("hub.mode") == "subscribe" && cfg.WebhookVerifyToken != "" &&
			tokenEqual(q.Get("hub.verify_token"), cfg.WebhookVerifyToken) && challenge != "" {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(challenge))
			return
		}
		writeErr(w, http.StatusForbidden, "Forbidden.")
		return
	}
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		log.Printf("webhook body read failed: %v", err)
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if cfg.AppSecret != "" {
		mac := hmac.New(sha256.New, []byte(cfg.AppSecret))
		mac.Write(body)
		expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if !tokenEqual(r.Header.Get("X-Hub-Signature-256"), expected) {
			log.Print("webhook signature mismatch")
			writeErr(w, http.StatusUnauthorized, "Invalid signature.")
			return
		}
	} else {
		log.Print("webhook signature not verified: FB_APP_SECRET is not set")
	}
	var payload struct {
		Entry []struct {
			Messaging []struct {
				Sender struct {
					ID string `json:"id"`
				} `json:"sender"`
				Recipient struct {
					ID string `json:"id"`
				} `json:"recipient"`
				Timestamp int64 `json:"timestamp"`
				Message   *struct {
					Mid  string `json:"mid"`
					Text string `json:"text"`
				} `json:"message"`
			} `json:"messaging"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		log.Printf("webhook payload parse failed: %v", err)
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	for _, entry := range payload.Entry {
		for _, m := range entry.Messaging {
			if m.Message == nil || m.Sender.ID == "" || m.Recipient.ID == "" || m.Message.Mid == "" {
				continue
			}
			created := utcNow()
			if m.Timestamp > 0 {
				created = time.UnixMilli(m.Timestamp).UTC().Format(time.RFC3339)
			}
			pageID := m.Recipient.ID
			convID := "psid:" + m.Sender.ID
			inserted, err := insertMessage(pageID, convID, messageInfo{
				MessageID: m.Message.Mid, SenderPSID: m.Sender.ID, SenderName: "",
				Direction: "in", Text: m.Message.Text, Created: created,
			})
			if err != nil {
				log.Printf("webhook store message failed: %v", err)
				continue
			}
			if inserted {
				if err := bumpConversation(pageID, convID, m.Sender.ID, created); err != nil {
					log.Printf("webhook store conversation failed: %v", err)
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ---- routing ----

func handleAPI(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case path == "login":
		handleLogin(w, r)
	case path == "logout":
		requireAuth(handleLogout)(w, r)
	case path == "me":
		requireAuth(handleMe)(w, r)
	case path == "pages":
		requireAuth(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				handleAddPage(w, r)
				return
			}
			handlePagesList(w, r)
		})(w, r)
	case path == "pages/validate":
		requireAuth(handleValidatePage)(w, r)
	case path == "settings/prompts":
		requireAuth(handlePrompts)(w, r)
	case len(parts) == 2 && parts[0] == "pages" && validID(parts[1]):
		requireAuth(func(w http.ResponseWriter, r *http.Request) { handleDeletePage(w, r, parts[1]) })(w, r)
	case len(parts) == 3 && parts[0] == "pages" && validID(parts[1]) && parts[2] == "posts":
		requireAuth(func(w http.ResponseWriter, r *http.Request) { handlePosts(w, r, parts[1]) })(w, r)
	case len(parts) == 4 && parts[0] == "pages" && validID(parts[1]) && parts[2] == "posts" && validPostID(parts[3]):
		requireAuth(func(w http.ResponseWriter, r *http.Request) { handlePostDetail(w, r, parts[1], parts[3]) })(w, r)
	case len(parts) == 3 && parts[0] == "pages" && validID(parts[1]) && parts[2] == "permissions":
		requireAuth(func(w http.ResponseWriter, r *http.Request) { handlePagePermissions(w, r, parts[1]) })(w, r)
	case len(parts) == 4 && parts[0] == "pages" && validID(parts[1]) && parts[2] == "permissions" && parts[3] == "recheck":
		requireAuth(func(w http.ResponseWriter, r *http.Request) { handlePagePermissionsRecheck(w, r, parts[1]) })(w, r)
	case len(parts) == 3 && parts[0] == "pages" && validID(parts[1]) && parts[2] == "conversations":
		requireAuth(func(w http.ResponseWriter, r *http.Request) { handleConversations(w, r, parts[1]) })(w, r)
	case len(parts) == 5 && parts[0] == "pages" && validID(parts[1]) && parts[2] == "conversations" && validConvID(parts[3]) && parts[4] == "messages":
		requireAuth(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				handleSendMessage(w, r, parts[1], parts[3])
				return
			}
			handleConversationMessages(w, r, parts[1], parts[3])
		})(w, r)
	default:
		writeErr(w, http.StatusNotFound, "Not found.")
	}
}

func loadConfig() {
	cfg = config{
		Port:               getenv("PORT", "8110"),
		AdminEmail:         os.Getenv("ADMIN_EMAIL"),
		AdminPassHash:      os.Getenv("ADMIN_PASSWORD_HASH"),
		PageToken:          os.Getenv("FB_PAGE_ACCESS_TOKEN"),
		PageID:             getenv("FB_PAGE_ID", "114696028361186"),
		PageName:           getenv("FB_PAGE_NAME", "E-commerce Myanmar"),
		AppID:              getenv("FB_APP_ID", "1181819004186961"),
		AppSecret:          os.Getenv("FB_APP_SECRET"),
		WebhookVerifyToken: os.Getenv("FB_WEBHOOK_VERIFY_TOKEN"),
		DBPath:             getenv("DB_PATH", "/opt/facebook-dashboard/facebook.db"),
		StaticDir:          getenv("STATIC_DIR", "frontend/dist"),
	}
	if !validID(cfg.PageID) {
		log.Fatal("invalid FB_PAGE_ID")
	}
	key, err := parseEncKey(os.Getenv("FB_TOKEN_ENCRYPTION_KEY"))
	if err != nil {
		log.Fatal("FB_TOKEN_ENCRYPTION_KEY missing or invalid")
	}
	cfg.TokenEncKey = key
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	hashPw := flag.Bool("hash-password", false, "read a password from stdin and print its bcrypt hash")
	flag.Parse()
	if *hashPw {
		pw, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err != nil {
			log.Fatal(err)
		}
		pw = bytes.TrimSpace(pw)
		if len(pw) < 12 {
			log.Fatal("password must be at least 12 characters")
		}
		h, err := bcrypt.GenerateFromPassword(pw, bcrypt.DefaultCost)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(string(h))
		return
	}
	loadConfig()
	if err := initDB(cfg.DBPath); err != nil {
		log.Fatalf("database init failed: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/api/", handleAPI)
	mux.HandleFunc("/webhook/meta", handleWebhookMeta)
	// Static frontend with SPA fallback.
	fs := http.FileServer(http.Dir(cfg.StaticDir))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/webhook/") || r.URL.Path == "/health" {
			writeErr(w, http.StatusNotFound, "Not found.")
			return
		}
		if _, err := os.Stat(cfg.StaticDir + r.URL.Path); err == nil && r.URL.Path != "/" {
			fs.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, cfg.StaticDir+"/index.html")
	})
	addr := "127.0.0.1:" + cfg.Port
	log.Printf("facebook dashboard listening on %s (page %s)", addr, cfg.PageID)
	log.Fatal(http.ListenAndServe(addr, securityHeaders(mux)))
}
