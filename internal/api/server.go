package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"library-management-api/internal/auth"
	"library-management-api/internal/repository"
)

type envelope struct {
	StatusCode   int  `json:"statusCode"`
	IsSuccess    bool `json:"isSuccess"`
	Result       any  `json:"result"`
	ErrorCode    any  `json:"errorCode"`
	ErrorMessage any  `json:"errorMessage"`
}
type Server struct {
	DB     *repository.Store
	Secret []byte
	TTL    time.Duration
	Mux    *http.ServeMux
}

func New(db *sql.DB, secret string, ttl time.Duration) *Server {
	s := &Server{DB: &repository.Store{DB: db}, Secret: []byte(secret), TTL: ttl, Mux: http.NewServeMux()}
	s.routes()
	return s
}
func (s *Server) Handler() http.Handler { return s.logging(s.Mux) }
func (s *Server) routes() {
	m := s.Mux
	m.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { ok(w, 200, map[string]string{"status": "ok"}) })
	m.HandleFunc("GET /api/health/db", func(w http.ResponseWriter, r *http.Request) {
		if e := s.DB.Health(r.Context()); e != nil {
			fail(w, 503, "DATABASE_UNAVAILABLE", "Database unavailable")
			return
		}
		ok(w, 200, map[string]string{"status": "connected"})
	})
	m.HandleFunc("POST /api/auth/register", s.register)
	m.HandleFunc("POST /api/auth/login", s.login)
	m.Handle("GET /api/auth/me", s.auth(http.HandlerFunc(s.me)))
	m.Handle("GET /api/books", s.auth(http.HandlerFunc(s.books)))
	m.Handle("POST /api/books", s.admin(http.HandlerFunc(s.createBook)))
	m.Handle("GET /api/books/search", s.auth(http.HandlerFunc(s.books)))
	m.Handle("GET /api/books/{id}", s.auth(http.HandlerFunc(s.book)))
	m.Handle("PUT /api/books/{id}", s.admin(http.HandlerFunc(s.updateBook)))
	m.Handle("DELETE /api/books/{id}", s.admin(http.HandlerFunc(s.deleteBook)))
	m.Handle("GET /api/readers", s.admin(http.HandlerFunc(s.readers)))
	m.Handle("POST /api/readers", s.admin(http.HandlerFunc(s.createReader)))
	m.Handle("GET /api/readers/{id}", s.admin(http.HandlerFunc(s.reader)))
	m.Handle("PUT /api/readers/{id}", s.admin(http.HandlerFunc(s.updateReader)))
	m.Handle("DELETE /api/readers/{id}", s.admin(http.HandlerFunc(s.deleteReader)))
	m.Handle("GET /api/readers/{id}/loans", s.admin(http.HandlerFunc(s.readerLoans)))
	m.Handle("GET /api/loans", s.admin(http.HandlerFunc(s.loans)))
	m.Handle("POST /api/loans", s.admin(http.HandlerFunc(s.borrow)))
	m.Handle("GET /api/loans/active", s.admin(http.HandlerFunc(s.activeLoans)))
	m.Handle("GET /api/loans/{id}", s.admin(http.HandlerFunc(s.loan)))
	m.Handle("PUT /api/loans/{id}/return", s.admin(http.HandlerFunc(s.returnLoan)))
	m.Handle("GET /api/statistics", s.admin(http.HandlerFunc(s.stats)))
}
func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}

type ctxKey string

const claimsKey ctxKey = "claims"

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if h == "" {
			fail(w, 401, "UNAUTHORIZED", "Bearer token required")
			return
		}
		c, e := auth.Parse(h, s.Secret)
		if e != nil {
			fail(w, 401, "UNAUTHORIZED", "Invalid or expired token")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey, c)))
	})
}
func (s *Server) admin(next http.Handler) http.Handler {
	return s.auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _ := r.Context().Value(claimsKey).(auth.Claims)
		if c.Role != "ADMIN" {
			fail(w, 403, "FORBIDDEN", "Administrator role required")
			return
		}
		next.ServeHTTP(w, r)
	}))
}
func ok(w http.ResponseWriter, status int, v any) {
	write(w, status, envelope{status, true, v, nil, nil})
}
func fail(w http.ResponseWriter, status int, code, msg string) {
	write(w, status, envelope{status, false, nil, code, msg})
}
func write(w http.ResponseWriter, status int, v envelope) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func decode(r *http.Request, v any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	d.DisallowUnknownFields()
	return d.Decode(v)
}
func id(r *http.Request) (int64, error) { return strconv.ParseInt(r.PathValue("id"), 10, 64) }
func (s *Server) dbError(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, repository.ErrNotFound):
		fail(w, 404, "NOT_FOUND", "Resource not found")
	case errors.Is(e, repository.ErrConflict):
		fail(w, 409, "CONFLICT", "Business rule conflict or duplicate value")
	case errors.Is(e, repository.ErrUnavailable):
		fail(w, 409, "BOOK_NOT_AVAILABLE", "No available copies")
	case errors.Is(e, repository.ErrLimit):
		fail(w, 409, "LOAN_LIMIT", "Reader already has five active loans")
	case errors.Is(e, repository.ErrForbidden):
		fail(w, 409, "READER_INACTIVE", "Reader is inactive")
	default:
		log.Printf("database error: %v", e)
		fail(w, 500, "INTERNAL_ERROR", "Unexpected server error")
	}
}
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if decode(r, &in) != nil || strings.TrimSpace(in.Username) == "" || strings.TrimSpace(in.Email) == "" || len(in.Password) < 8 {
		fail(w, 400, "INVALID_INPUT", "username, email and password (8+ characters) are required")
		return
	}
	hash, e := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if e != nil {
		fail(w, 500, "INTERNAL_ERROR", "Could not secure password")
		return
	}
	u, e := s.DB.CreateUser(r.Context(), in.Username, in.Email, string(hash))
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 201, u)
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if decode(r, &in) != nil {
		fail(w, 400, "INVALID_JSON", "Invalid JSON")
		return
	}
	u, hash, e := s.DB.UserByEmail(r.Context(), in.Email)
	if e != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		fail(w, 401, "INVALID_CREDENTIALS", "Email or password is incorrect")
		return
	}
	token, e := auth.Sign(auth.Claims{UserID: u.ID, Role: u.Role, Expires: time.Now().Add(s.TTL).Unix()}, s.Secret)
	if e != nil {
		fail(w, 500, "TOKEN_ERROR", "Could not create token")
		return
	}
	ok(w, 200, map[string]any{"token": token, "tokenType": "Bearer", "expiresIn": int(s.TTL.Seconds()), "user": u})
}
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	c := r.Context().Value(claimsKey).(auth.Claims)
	u, e := s.DB.UserByID(r.Context(), c.UserID)
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, u)
}
func (s *Server) books(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := map[string]string{}
	for _, k := range []string{"title", "author", "genre", "year"} {
		f[k] = q.Get(k)
	}
	v, e := s.DB.Books(r.Context(), f)
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, v)
}
func (s *Server) book(w http.ResponseWriter, r *http.Request) {
	n, e := id(r)
	if e != nil {
		fail(w, 400, "INVALID_ID", "Invalid ID")
		return
	}
	v, e := s.DB.Book(r.Context(), n)
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, v)
}
func (s *Server) createBook(w http.ResponseWriter, r *http.Request) {
	var b repository.Book
	if decode(r, &b) != nil || b.Title == "" || b.Author == "" || b.Genre == "" || b.TotalCopies < 0 || b.AvailableCopies < 0 || b.AvailableCopies > b.TotalCopies {
		fail(w, 400, "INVALID_BOOK", "Invalid book fields")
		return
	}
	if e := s.DB.CreateBook(r.Context(), &b); e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 201, b)
}
func (s *Server) updateBook(w http.ResponseWriter, r *http.Request) {
	n, e := id(r)
	var b repository.Book
	if e != nil || decode(r, &b) != nil || b.Title == "" || b.Author == "" || b.Genre == "" || b.TotalCopies < 0 || b.AvailableCopies < 0 || b.AvailableCopies > b.TotalCopies {
		fail(w, 400, "INVALID_BOOK", "Invalid book or ID")
		return
	}
	b.ID = n
	if e = s.DB.UpdateBook(r.Context(), n, b); e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, b)
}
func (s *Server) deleteBook(w http.ResponseWriter, r *http.Request) {
	n, e := id(r)
	if e != nil {
		fail(w, 400, "INVALID_ID", "Invalid ID")
		return
	}
	if e = s.DB.DeleteBook(r.Context(), n); e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, map[string]string{"message": "deleted"})
}
func (s *Server) readers(w http.ResponseWriter, r *http.Request) {
	v, e := s.DB.Readers(r.Context(), r.URL.Query().Get("name"))
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, v)
}
func (s *Server) reader(w http.ResponseWriter, r *http.Request) {
	n, e := id(r)
	if e != nil {
		fail(w, 400, "INVALID_ID", "Invalid ID")
		return
	}
	v, e := s.DB.Reader(r.Context(), n)
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, v)
}
func (s *Server) createReader(w http.ResponseWriter, r *http.Request) {
	var x repository.Reader
	if decode(r, &x) != nil || x.FirstName == "" || x.LastName == "" || x.Email == "" || x.Age < 0 {
		fail(w, 400, "INVALID_READER", "Invalid reader fields")
		return
	}
	if e := s.DB.CreateReader(r.Context(), &x); e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 201, x)
}
func (s *Server) updateReader(w http.ResponseWriter, r *http.Request) {
	n, e := id(r)
	var x repository.Reader
	if e != nil || decode(r, &x) != nil || x.FirstName == "" || x.LastName == "" || x.Email == "" || x.Age < 0 {
		fail(w, 400, "INVALID_READER", "Invalid reader or ID")
		return
	}
	if e = s.DB.UpdateReader(r.Context(), n, x); e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, x)
}
func (s *Server) deleteReader(w http.ResponseWriter, r *http.Request) {
	n, e := id(r)
	if e != nil {
		fail(w, 400, "INVALID_ID", "Invalid ID")
		return
	}
	if e = s.DB.DeleteReader(r.Context(), n); e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, map[string]string{"message": "deleted"})
}
func (s *Server) readerLoans(w http.ResponseWriter, r *http.Request) {
	n, e := id(r)
	if e != nil {
		fail(w, 400, "INVALID_ID", "Invalid ID")
		return
	}
	v, e := s.DB.Loans(r.Context(), false, n)
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, v)
}
func (s *Server) loans(w http.ResponseWriter, r *http.Request) {
	v, e := s.DB.Loans(r.Context(), false, 0)
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, v)
}
func (s *Server) activeLoans(w http.ResponseWriter, r *http.Request) {
	v, e := s.DB.Loans(r.Context(), true, 0)
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, v)
}
func (s *Server) loan(w http.ResponseWriter, r *http.Request) {
	n, e := id(r)
	if e != nil {
		fail(w, 400, "INVALID_ID", "Invalid ID")
		return
	}
	v, e := s.DB.Loan(r.Context(), n)
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, v)
}
func (s *Server) borrow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BookID   int64 `json:"bookId"`
		ReaderID int64 `json:"readerId"`
	}
	if decode(r, &in) != nil || in.BookID <= 0 || in.ReaderID <= 0 {
		fail(w, 400, "INVALID_INPUT", "bookId and readerId are required")
		return
	}
	v, e := s.DB.Borrow(r.Context(), in.BookID, in.ReaderID)
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 201, v)
}
func (s *Server) returnLoan(w http.ResponseWriter, r *http.Request) {
	n, e := id(r)
	if e != nil {
		fail(w, 400, "INVALID_ID", "Invalid ID")
		return
	}
	v, e := s.DB.Return(r.Context(), n)
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, v)
}
func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	v, e := s.DB.Statistics(r.Context())
	if e != nil {
		s.dbError(w, e)
		return
	}
	ok(w, 200, v)
}
