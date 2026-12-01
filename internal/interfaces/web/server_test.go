package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/duongnhatkhoa04/difflikegit/internal/infrastructure/sqlitedb"
	"github.com/duongnhatkhoa04/difflikegit/internal/infrastructure/store"
	"github.com/duongnhatkhoa04/difflikegit/internal/usecase"
)

func newTestServer() *Server {
	return NewServer(usecase.NewApp(usecase.Deps{DB: sqlitedb.NewGateway(), Storage: store.NewFactory()}))
}

func TestGuard(t *testing.T) {
	s := newTestServer()
	cases := []struct {
		name, method, host, header string
		want                       int
	}{
		{"đọc từ localhost", http.MethodGet, "127.0.0.1:7788", "", http.StatusOK},
		{"chặn DNS rebinding", http.MethodGet, "evil.example:7788", "", http.StatusForbidden},
		{"chặn CSRF (thiếu header)", http.MethodPost, "127.0.0.1:7788", "", http.StatusForbidden},
		{"ghi có header", http.MethodPost, "localhost:7788", "1", http.StatusPreconditionRequired},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := "/api/repo"
			if c.method == http.MethodPost {
				path = "/api/commit"
			}
			req := httptest.NewRequest(c.method, path, strings.NewReader(`{"message":"x"}`))
			req.Host = c.host
			if c.header != "" {
				req.Header.Set("X-Dbgit", c.header)
			}
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, req)
			if rec.Code != c.want {
				t.Fatalf("status %d, muốn %d: %s", rec.Code, c.want, rec.Body.String())
			}
		})
	}
}

func TestStaticServed(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "127.0.0.1:7788"
	newTestServer().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "dbgit") {
		t.Fatalf("trang chủ: %d", rec.Code)
	}
}
