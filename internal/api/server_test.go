package api

import (
	"database/sql"
	"library-management-api/internal/auth"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testServer() *Server { return New(&sql.DB{}, "01234567890123456789012345678901", time.Hour) }
func TestHealthEndpoint(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	w := httptest.NewRecorder()
	testServer().Handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"isSuccess":true`) {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}
func TestProtectedEndpointWithoutToken(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/books", nil)
	w := httptest.NewRecorder()
	testServer().Handler().ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("want 401 got %d", w.Code)
	}
}
func TestProtectedEndpointInvalidToken(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/books", nil)
	r.Header.Set("Authorization", "Bearer invalid.token.value")
	w := httptest.NewRecorder()
	testServer().Handler().ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("want 401 got %d", w.Code)
	}
}
func TestUserCannotAccessAdminEndpoint(t *testing.T) {
	s := testServer()
	token, _ := auth.Sign(auth.Claims{UserID: 1, Role: "USER", Expires: time.Now().Add(time.Hour).Unix()}, s.Secret)
	r := httptest.NewRequest(http.MethodGet, "/api/readers", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("want 403 got %d", w.Code)
	}
}
func TestMalformedBookID(t *testing.T) {
	s := testServer()
	token, _ := auth.Sign(auth.Claims{UserID: 1, Role: "USER", Expires: time.Now().Add(time.Hour).Unix()}, s.Secret)
	r := httptest.NewRequest(http.MethodGet, "/api/books/nope", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("want 400 got %d", w.Code)
	}
}
