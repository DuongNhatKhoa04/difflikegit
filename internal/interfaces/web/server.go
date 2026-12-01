// Package web là giao diện web local của dbgit: REST API JSON + trang tĩnh nhúng sẵn.
package web

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/infrastructure/sqlitedb"
	"github.com/duongnhatkhoa04/difflikegit/internal/usecase"
)

//go:embed static
var staticFS embed.FS

// Server phục vụ API và giao diện.
type Server struct {
	app *usecase.App
	mux *http.ServeMux
	// Ứng dụng một người dùng: tuần tự hoá mọi request để tránh ghi đồng thời vào DB/repo.
	mu        sync.Mutex
	uploadDir string
}

// NewServer tạo server và đăng ký route.
func NewServer(app *usecase.App) *Server {
	s := &Server{app: app, mux: http.NewServeMux()}
	s.routes()
	return s
}

// ServeHTTP để Server dùng được như http.Handler (tiện cho test).
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.guard(s.mux).ServeHTTP(w, r) }

// ListenAndServe lắng nghe tại addr (chỉ 127.0.0.1) và tuỳ chọn mở trình duyệt.
func (s *Server) ListenAndServe(addr string, openBrowser bool) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("không mở được cổng %s: %w", addr, err)
	}
	url := "http://" + ln.Addr().String() + "/"
	log.Printf("dbgit đang chạy tại %s (Ctrl+C để thoát)", url)
	if openBrowser {
		go func() {
			time.Sleep(300 * time.Millisecond)
			openURL(url)
		}()
	}
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	return srv.Serve(ln)
}

// guard: chặn DNS-rebinding (Host phải là localhost) và CSRF (request ghi cần header X-Dbgit).
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "127.0.0.1" && host != "localhost" && host != "::1" && host != "" {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Dbgit") != "1" {
			http.Error(w, "thiếu header X-Dbgit", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// handler là chữ ký handler API trả về dữ liệu JSON hoặc lỗi.
type handler func(r *http.Request) (any, error)

// api bọc handler: khoá tuần tự, mã hoá JSON, ánh xạ lỗi nghiệp vụ → mã HTTP.
func (s *Server) api(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		data, err := h(r)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err != nil {
			w.WriteHeader(statusOf(err))
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		if data == nil {
			data = map[string]bool{"ok": true}
		}
		_ = json.NewEncoder(w).Encode(data)
	}
}

func statusOf(err error) int {
	switch {
	case errors.Is(err, domain.ErrNotRepository):
		return http.StatusPreconditionRequired
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrDirty), errors.Is(err, domain.ErrMergeActive), errors.Is(err, domain.ErrUnresolved),
		errors.Is(err, domain.ErrNoMerge), errors.Is(err, domain.ErrNothingToSave), errors.Is(err, domain.ErrAlreadyRepo),
		errors.Is(err, sqlitedb.ErrFileBusy):
		return http.StatusConflict
	case errors.Is(err, errBadRequest), errors.Is(err, domain.ErrInvalidName):
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

var errBadRequest = errors.New("yêu cầu không hợp lệ")

func badRequest(format string, a ...any) error {
	return fmt.Errorf("%w: %s", errBadRequest, fmt.Sprintf(format, a...))
}

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20)).Decode(v); err != nil {
		return badRequest("JSON không hợp lệ: %v", err)
	}
	return nil
}

func q(r *http.Request, k string) string { return strings.TrimSpace(r.URL.Query().Get(k)) }

func qInt(r *http.Request, k string, def int) int {
	if v, err := strconv.Atoi(q(r, k)); err == nil {
		return v
	}
	return def
}

func qBool(r *http.Request, k string) bool {
	v := q(r, k)
	return v == "1" || v == "true"
}

func rowQuery(r *http.Request) usecase.RowQuery {
	return usecase.RowQuery{Table: q(r, "table"), Kind: q(r, "kind"), Offset: qInt(r, "offset", 0),
		Limit: qInt(r, "limit", 100), Filter: q(r, "filter"), Impact: qBool(r, "impact"),
		Key: q(r, "key"), Fields: qBool(r, "fields")}
}

func (s *Server) static() http.Handler {
	sub, _ := fs.Sub(staticFS, "static")
	return http.FileServer(http.FS(sub))
}

func openURL(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
