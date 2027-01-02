package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CookieName carries the session token (DL-34). The __Host- prefix requires
// Secure, Path=/ and no Domain, which are set below.
const CookieName = "__Host-session"

// Server answers the session routes of the HTTP API (H1-12).
type Server struct {
	Pool    *pgxpool.Pool
	Origin  string
	Limiter *Limiter
	Now     func() time.Time
	Log     func(kind, detail string)
	WebDir  string
	MapFile string
}

func New(pool *pgxpool.Pool, origin string, now func() time.Time, log func(kind, detail string), webDir string) *Server {
	if log == nil {
		log = func(string, string) {}
	}
	return &Server{Pool: pool, Origin: origin, Limiter: NewLimiter(now), Now: now, Log: log, WebDir: webDir}
}

type route struct {
	pattern string
	handler func(http.ResponseWriter, *http.Request)
}

// routes is the single list of registered routes: Handler serves it and
// Routes exposes it, so a new route without an attack case in TestAttacks
// turns the suite red.
func (s *Server) routes() []route {
	return []route{
		{"POST /api/v1/session", s.signIn},
		{"DELETE /api/v1/session", s.signOut},
		{"GET /api/v1/session", s.session},
		{"GET /api/v1/assets", s.assets},
		{"GET /api/v1/assets/{id}/readings", s.readings},
		{"GET /api/v1/alerts", s.alerts},
		{"POST /api/v1/alerts/{id}/acknowledge", s.acknowledge},
	}
}

// Handler routes every API route and serves the built web app for everything
// outside /api/. There is no session middleware: every route opens its own
// transaction with security.open_request (DL-37).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, r := range s.routes() {
		mux.HandleFunc(r.pattern, r.handler)
	}
	web := newStaticWeb(s.WebDir, s.MapFile, s.Log)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			mux.ServeHTTP(w, r)
			return
		}
		web.ServeHTTP(w, r)
	})
}

// Routes lists the method and pattern of every registered route (H1-15).
func (s *Server) Routes() []string {
	out := make([]string, 0, len(s.routes()))
	for _, r := range s.routes() {
		out = append(out, r.pattern)
	}
	return out
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
}

// guard rejects unsafe requests whose Origin is not the configured application origin.
func (s *Server) guard(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Origin") != s.Origin {
		writeErr(w, http.StatusForbidden, "forbidden origin")
		return false
	}
	return true
}

// clientIP is the address to throttle: the TCP peer, or when that peer is a
// local reverse proxy, the last address the proxy appended to X-Forwarded-For.
// A direct client cannot choose its address.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		last := ""
		for _, part := range strings.Split(r.Header.Get("X-Forwarded-For"), ",") {
			if forwarded := net.ParseIP(strings.TrimSpace(part)); forwarded != nil {
				last = forwarded.String()
			}
		}
		if last != "" {
			return last
		}
	}
	return host
}

type signInBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	OrgID    *int64 `json:"org_id"`
}

type signInResponse struct {
	User struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"user"`
	Orgs []orgJSON `json:"orgs"`
}

type orgJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

func parseSignIn(w http.ResponseWriter, r *http.Request) (email, password string, orgID *int64, ok bool) {
	if ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || ct != "application/json" {
		writeErr(w, http.StatusUnsupportedMediaType, "json required")
		return "", "", nil, false
	}
	var body signInBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid body")
		return "", "", nil, false
	}
	return strings.ToLower(strings.TrimSpace(body.Email)), body.Password, body.OrgID, true
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	email, password, orgID, ok := parseSignIn(w, r)
	if !ok {
		return
	}
	ip := clientIP(r)
	if allowed, wait := s.Limiter.TryFail(email, ip); !allowed {
		tooMany(w, wait)
		return
	}
	userID, name, ok, err := s.checkPassword(r, email, password)
	if err != nil {
		s.Limiter.Abort(email, ip)
		s.Log("signin_error", "login_account: "+err.Error())
		writeErr(w, http.StatusServiceUnavailable, "could not sign in")
		return
	}
	if !ok {
		writeErr(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	s.Limiter.Succeed(email, ip)
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		writeErr(w, http.StatusInternalServerError, "could not sign in")
		return
	}
	raw := base64.RawURLEncoding.EncodeToString(token)
	sum := sha256.Sum256([]byte(raw))
	device := r.UserAgent()
	if device == "" {
		device = "unknown"
	}
	var orgArg any
	if orgID != nil {
		orgArg = *orgID
	}
	if _, err := s.Pool.Exec(r.Context(), `select security.open_session($1, $2, $3, $4::bigint)`, userID, sum[:], device, orgArg); err != nil {
		s.Log("signin_error", err.Error())
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "42501" {
			writeErr(w, http.StatusForbidden, "organization not allowed")
			return
		}
		writeErr(w, http.StatusInternalServerError, "could not sign in")
		return
	}
	orgs, err := s.orgs(r, sum[:])
	if err != nil {
		s.Log("signin_error", err.Error())
		writeErr(w, http.StatusInternalServerError, "could not sign in")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: raw, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	var out signInResponse
	out.User.ID, out.User.Name, out.User.Email = userID, name, email
	out.Orgs = orgs
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func tooMany(w http.ResponseWriter, wait time.Duration) {
	secs := int(math.Ceil(wait.Seconds()))
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	writeErr(w, http.StatusTooManyRequests, "too many attempts")
}

// checkPassword verifies the password doing the same Argon2id work whether the
// account exists or not, so the answer time does not reveal valid emails.
func (s *Server) checkPassword(r *http.Request, email, password string) (id int64, name string, ok bool, err error) {
	var active bool
	var hash string
	err = s.Pool.QueryRow(r.Context(), `select user_id, name, active, pass_hash from security.login_account($1)`, email).
		Scan(&id, &name, &active, &hash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, "", false, err
	}
	if err != nil || hash == "" {
		VerifyPassword(dummyHash, password)
		return 0, "", false, nil
	}
	if !VerifyPassword(hash, password) || !active {
		return 0, "", false, nil
	}
	return id, name, true, nil
}

func (s *Server) orgs(r *http.Request, tokenHash []byte) ([]orgJSON, error) {
	rows, err := s.Pool.Query(r.Context(), `select org_id, org_name, role from security.session_orgs($1)`, tokenHash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []orgJSON{}
	for rows.Next() {
		var o orgJSON
		if err := rows.Scan(&o.ID, &o.Name, &o.Role); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// session answers whether the presented cookie still names a live session, so a
// reload keeps the signed-in interface instead of asking to sign in again
// (OMA-1). It reads no customer data and changes nothing.
func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	_, tokenHash, ok := sessionToken(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "no session")
		return
	}
	var orgID *int64
	err := s.Pool.QueryRow(r.Context(), `select security.session_org($1::bytea)`, tokenHash).Scan(&orgID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && orgID == nil) {
		writeErr(w, http.StatusUnauthorized, "no session")
		return
	}
	if err != nil {
		s.Log("session_error", err.Error())
		writeErr(w, http.StatusInternalServerError, "could not check session")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		writeErr(w, http.StatusUnauthorized, "no session")
		return
	}
	if _, err := base64.RawURLEncoding.DecodeString(c.Value); err != nil {
		writeErr(w, http.StatusUnauthorized, "no session")
		return
	}
	sum := sha256.Sum256([]byte(c.Value))
	var closed bool
	if err := s.Pool.QueryRow(r.Context(), `select security.close_session($1)`, sum[:]).Scan(&closed); err != nil {
		s.Log("signout_error", "close_session: "+err.Error())
		writeErr(w, http.StatusInternalServerError, "could not sign out")
		return
	}
	if !closed {
		writeErr(w, http.StatusUnauthorized, "no session")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}
