// Package cli là giao diện dòng lệnh của dbgit (Command pattern: mỗi lệnh là
// một Command đăng ký vào Registry).
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/usecase"
)

// Context là những gì một lệnh cần để chạy.
type Context struct {
	App   *usecase.App
	Out   io.Writer
	Err   io.Writer
	Cwd   string
	Serve func(addr string, openBrowser bool) error // khởi động web UI (tiêm từ main)
}

// Command là một lệnh CLI.
type Command interface {
	Name() string
	Summary() string
	Run(ctx *Context, args []string) error
}

// Registry giữ danh sách lệnh.
type Registry struct {
	cmds    map[string]Command
	aliases map[string]string
	def     string
}

// NewRegistry tạo registry với các lệnh mặc định.
func NewRegistry() *Registry {
	r := &Registry{cmds: map[string]Command{}, aliases: map[string]string{}, def: "ui"}
	for _, c := range []Command{
		initCmd{}, statusCmd{}, diffCmd{}, commitCmd{}, logCmd{}, showCmd{},
		branchCmd{}, checkoutCmd{}, tagCmd{}, mergeCmd{}, restoreCmd{}, discardCmd{},
		exportCmd{}, compareCmd{}, jsonCmd{}, relationsCmd{}, uiCmd{},
	} {
		r.Register(c)
	}
	r.aliases["st"] = "status"
	r.aliases["ci"] = "commit"
	r.aliases["co"] = "checkout"
	return r
}

// Register thêm một lệnh (mở rộng mà không cần sửa Registry — Open/Closed).
func (r *Registry) Register(c Command) { r.cmds[c.Name()] = c }

// Run chạy lệnh theo tham số dòng lệnh.
func (r *Registry) Run(ctx *Context, args []string) error {
	name := r.def
	if len(args) > 0 {
		name, args = args[0], args[1:]
	}
	// `dbgit --port 9000` hoặc kéo-thả file .db vào dbgit.exe → lệnh mặc định (ui).
	if (strings.HasPrefix(name, "-") && name != "-h" && name != "--help") || isDBFile(name) {
		args, name = append([]string{name}, args...), r.def
	}
	if name == "help" || name == "-h" || name == "--help" {
		r.usage(ctx.Out)
		return nil
	}
	if a, ok := r.aliases[name]; ok {
		name = a
	}
	c, ok := r.cmds[name]
	if !ok {
		r.usage(ctx.Err)
		return fmt.Errorf("lệnh không tồn tại: %s", name)
	}
	if name != "init" && name != "compare" && name != "json" && name != "ui" {
		if err := ctx.App.Open(ctx.Cwd); err != nil {
			return err
		}
	}
	return c.Run(ctx, args)
}

func (r *Registry) usage(w io.Writer) {
	fmt.Fprintln(w, "dbgit — quản lý phiên bản database SQLite giống git")
	fmt.Fprintln(w, "\nCách dùng: dbgit <lệnh> [tham số]   (không có lệnh = mở giao diện web)")
	fmt.Fprintln(w, "\nCác lệnh:")
	names := make([]string, 0, len(r.cmds))
	for n := range r.cmds {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(w, "  %-10s %s\n", n, r.cmds[n].Summary())
	}
	fmt.Fprintln(w, "\nRevision: WORKING (file hiện tại), HEAD, HEAD~1, tên branch, tag, mã commit, file:<đường dẫn .db>")
	fmt.Fprintln(w, "Xem tham số chi tiết: dbgit <lệnh> -h")
}

// newFlags tạo FlagSet in hướng dẫn bằng tiếng Việt.
func newFlags(ctx *Context, name, usage string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(ctx.Err)
	fs.Usage = func() {
		fmt.Fprintf(ctx.Err, "Cách dùng: dbgit %s %s\n", name, usage)
		fs.PrintDefaults()
	}
	return fs
}

// parse hỗ trợ đặt cờ sau tham số vị trí (vd. `dbgit diff HEAD~1 --table Bill`).
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

// Main là điểm vào CLI; trả về mã thoát.
func Main(ctx *Context, args []string) int {
	err := NewRegistry().Run(ctx, args)
	if err == nil {
		return 0
	}
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	fmt.Fprintln(ctx.Err, "Lỗi:", err)
	return 1
}

func isDBFile(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	if ext != ".db" && ext != ".sqlite" && ext != ".sqlite3" && ext != ".db3" {
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
