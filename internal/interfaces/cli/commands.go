package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/usecase"
)

// ---------------- init ----------------

type initCmd struct{}

func (initCmd) Name() string { return "init" }
func (initCmd) Summary() string {
	return "Tạo repo cho một file .db và commit snapshot đầu tiên"
}
func (initCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "init", "<file.db> [--author tên]")
	author := fs.String("author", "", "tên người commit")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		fs.Usage()
		return fmt.Errorf("cần đúng 1 file .db")
	}
	c, err := ctx.App.Init(pos[0], *author)
	if err != nil {
		return err
	}
	fmt.Fprintf(ctx.Out, "Đã tạo repo tại %s\n", filepath.Join(filepath.Dir(mustAbs(pos[0])), ".dbgit"))
	fmt.Fprintf(ctx.Out, "Commit đầu tiên %s: %d bảng, %d dòng\n", c.ID.Short(), c.Stats.Tables, c.Stats.Rows)
	return nil
}

func mustAbs(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

// ---------------- status ----------------

type statusCmd struct{}

func (statusCmd) Name() string { return "status" }
func (statusCmd) Summary() string {
	return "Xem thay đổi của file DB so với commit gần nhất"
}
func (statusCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "status", "[--impact]")
	impact := fs.Bool("impact", false, "phân tích bảng bị ảnh hưởng")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	svc, err := ctx.App.Changes()
	if err != nil {
		return err
	}
	st, err := svc.Status(*impact)
	if err != nil {
		return err
	}
	fmt.Fprintf(ctx.Out, "Branch %s · DB %s\n", st.Branch, st.Database)
	if st.Head != nil {
		fmt.Fprintf(ctx.Out, "HEAD %s %s\n", st.Head.ID.Short(), firstLine(st.Head.Message))
	}
	if st.Merging {
		fmt.Fprintln(ctx.Out, "⚠ Đang merge dở — dùng `dbgit merge --status`")
	}
	if st.Clean {
		fmt.Fprintln(ctx.Out, "Không có thay đổi.")
		return nil
	}
	printDiff(ctx.Out, st.Diff)
	return nil
}

func printDiff(w io.Writer, d *usecase.DiffView) {
	fmt.Fprintf(w, "\n%d bảng thay đổi · +%d ~%d -%d dòng\n", len(d.Tables), d.Added, d.Modified, d.Removed)
	for _, t := range d.Tables {
		mark := "M"
		switch t.Status {
		case "added":
			mark = "A"
		case "removed":
			mark = "D"
		}
		extra := ""
		if t.SchemaChanged && t.Status == "modified" {
			extra = " [đổi cấu trúc]"
		}
		fmt.Fprintf(w, "  %s %-24s +%-5d ~%-5d -%-5d%s\n", mark, t.Name, t.Added, t.Modified, t.Removed, extra)
	}
	for _, o := range d.Objects {
		fmt.Fprintf(w, "  %s %s %s\n", strings.ToUpper(o.Status[:1]), o.Type, o.Name)
	}
	if len(d.Impact) > 0 {
		fmt.Fprintln(w, "\nBảng có thể bị ảnh hưởng:")
		for _, im := range d.Impact {
			warn := ""
			if im.Warnings > 0 {
				warn = fmt.Sprintf(" ⚠ %d cảnh báo", im.Warnings)
			}
			fmt.Fprintf(w, "  %-24s %d dòng liên quan (qua %s)%s\n", im.Table, im.Rows, strings.Join(im.Via, ", "), warn)
		}
	}
}

// ---------------- diff ----------------

type diffCmd struct{}

func (diffCmd) Name() string    { return "diff" }
func (diffCmd) Summary() string { return "So sánh 2 revision (mặc định HEAD với WORKING)" }
func (diffCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "diff", "[từ] [đến] [--table T] [--limit N] [--sql]")
	table := fs.String("table", "", "xem chi tiết dòng của bảng")
	limit := fs.Int("limit", 50, "số dòng tối đa khi xem chi tiết")
	asSQL := fs.Bool("sql", false, "xuất dạng SQL patch")
	impact := fs.Bool("impact", false, "phân tích ảnh hưởng")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	from, to := usecase.RevHead, usecase.RevWorking
	if len(pos) >= 1 {
		from = pos[0]
	}
	if len(pos) >= 2 {
		to = pos[1]
	}
	if *asSQL {
		ex, err := ctx.App.Exports()
		if err != nil {
			return err
		}
		return ex.ExportSQL(ctx.Out, from, to)
	}
	h, err := ctx.App.History()
	if err != nil {
		return err
	}
	if *table == "" {
		d, err := h.Diff(from, to, *impact)
		if err != nil {
			return err
		}
		fmt.Fprintf(ctx.Out, "%s → %s\n", d.FromLabel, d.ToLabel)
		printDiff(ctx.Out, d)
		return nil
	}
	page, err := h.DiffRows(from, to, usecase.RowQuery{Table: *table, Limit: *limit, Impact: *impact})
	if err != nil {
		return err
	}
	printRows(ctx.Out, page)
	return nil
}

func printRows(w io.Writer, p *usecase.RowPage) {
	fmt.Fprintf(w, "Bảng %s · khoá %s (%s) · %d dòng thay đổi\n", p.Table, strings.Join(p.Key, ", "), p.KeySource, p.Total)
	for _, r := range p.Rows {
		sign := map[string]string{"add": "+", "del": "-", "mod": "~"}[r.Kind]
		fmt.Fprintf(w, "\n%s [%s]\n", sign, r.Key)
		for _, c := range r.Cells {
			switch {
			case r.Kind == "mod" && c.Changed && c.IsJSON:
				fmt.Fprintf(w, "    %s (JSON):\n", c.Col)
				for _, j := range c.JSON {
					switch j.Op {
					case "add":
						fmt.Fprintf(w, "      + %s = %s\n", j.Path, j.New)
					case "del":
						fmt.Fprintf(w, "      - %s = %s\n", j.Path, j.Old)
					default:
						fmt.Fprintf(w, "      ~ %s: %s → %s\n", j.Path, j.Old, j.New)
					}
				}
			case r.Kind == "mod" && c.Changed:
				fmt.Fprintf(w, "    %s: %s → %s\n", c.Col, disp(c.Old), disp(c.New))
			case r.Kind == "add" && c.New != nil:
				fmt.Fprintf(w, "    %s = %s\n", c.Col, short(disp(c.New)))
			case r.Kind == "del" && c.Old != nil:
				fmt.Fprintf(w, "    %s = %s\n", c.Col, short(disp(c.Old)))
			}
		}
		for _, e := range r.Impact {
			icon := "→"
			if e.Severity == "warn" {
				icon = "⚠"
			}
			fmt.Fprintf(w, "    %s %s\n", icon, e.Message)
		}
	}
	if p.Total > len(p.Rows) {
		fmt.Fprintf(w, "\n… còn %d dòng (dùng --limit)\n", p.Total-len(p.Rows))
	}
}

func disp(v *domain.Value) string {
	if v == nil {
		return "∅"
	}
	return v.Display()
}

func short(s string) string {
	if len([]rune(s)) > 120 {
		return string([]rune(s)[:117]) + "…"
	}
	return s
}

// ---------------- commit ----------------

type commitCmd struct{}

func (commitCmd) Name() string { return "commit" }
func (commitCmd) Summary() string {
	return "Lưu trạng thái hiện tại của file DB thành commit"
}
func (commitCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "commit", `-m "nội dung"`)
	msg := fs.String("m", "", "commit message")
	author := fs.String("author", "", "tên người commit")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	svc, err := ctx.App.Changes()
	if err != nil {
		return err
	}
	c, err := svc.Commit(*msg, *author)
	if err != nil {
		return err
	}
	fmt.Fprintf(ctx.Out, "[%s] %s · +%d ~%d -%d trong %d bảng\n", c.ID.Short(), firstLine(c.Message), c.Stats.Added, c.Stats.Modified, c.Stats.Removed, c.Stats.Tables)
	return nil
}

// ---------------- log / show ----------------

type logCmd struct{}

func (logCmd) Name() string    { return "log" }
func (logCmd) Summary() string { return "Xem lịch sử commit" }
func (logCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "log", "[revision] [--table T] [-n N]")
	table := fs.String("table", "", "chỉ commit có thay đổi bảng này")
	n := fs.Int("n", 30, "số commit")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	q := usecase.LogQuery{Table: *table, Limit: *n}
	if len(pos) > 0 {
		q.Rev = pos[0]
	}
	h, err := ctx.App.History()
	if err != nil {
		return err
	}
	entries, err := h.Log(q)
	if err != nil {
		return err
	}
	for _, e := range entries {
		var refs []string
		if e.Head {
			refs = append(refs, "HEAD")
		}
		for _, r := range e.Refs {
			if r.Kind == domain.TagRef {
				refs = append(refs, "tag:"+r.Name)
			} else {
				refs = append(refs, r.Name)
			}
		}
		dec := ""
		if len(refs) > 0 {
			dec = " (" + strings.Join(refs, ", ") + ")"
		}
		mergeMark := ""
		if e.IsMerge() {
			mergeMark = "⤨ "
		}
		fmt.Fprintf(ctx.Out, "%s %s%s%s\n    %s · %s · +%d ~%d -%d\n", e.ID.Short(), mergeMark, firstLine(e.Message), dec,
			e.Author, e.Time.Format("02/01/2006 15:04"), e.Stats.Added, e.Stats.Modified, e.Stats.Removed)
	}
	return nil
}

type showCmd struct{}

func (showCmd) Name() string    { return "show" }
func (showCmd) Summary() string { return "Xem chi tiết một commit" }
func (showCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "show", "[revision]")
	impact := fs.Bool("impact", false, "phân tích ảnh hưởng")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	rev := usecase.RevHead
	if len(pos) > 0 {
		rev = pos[0]
	}
	h, err := ctx.App.History()
	if err != nil {
		return err
	}
	d, err := h.Show(rev, *impact)
	if err != nil {
		return err
	}
	c := d.Commit
	fmt.Fprintf(ctx.Out, "commit %s\nTác giả: %s\nThời gian: %s\n", c.ID, c.Author, c.Time.Format("02/01/2006 15:04:05"))
	if len(c.Parents) > 1 {
		fmt.Fprintf(ctx.Out, "Merge: %s %s\n", c.Parents[0].Short(), c.Parents[1].Short())
	}
	fmt.Fprintf(ctx.Out, "\n    %s\n", strings.ReplaceAll(c.Message, "\n", "\n    "))
	printDiff(ctx.Out, d.Diff)
	return nil
}

// ---------------- branch / checkout / tag ----------------

type branchCmd struct{}

func (branchCmd) Name() string    { return "branch" }
func (branchCmd) Summary() string { return "Liệt kê / tạo / xoá branch" }
func (branchCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "branch", "[tên [từ-revision]] [-d tên]")
	del := fs.String("d", "", "xoá branch")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	svc, err := ctx.App.Branches()
	if err != nil {
		return err
	}
	switch {
	case *del != "":
		if err := svc.Delete(*del); err != nil {
			return err
		}
		fmt.Fprintf(ctx.Out, "Đã xoá branch %s\n", *del)
	case len(pos) > 0:
		from := usecase.RevHead
		if len(pos) > 1 {
			from = pos[1]
		}
		if err := svc.Create(pos[0], from); err != nil {
			return err
		}
		fmt.Fprintf(ctx.Out, "Đã tạo branch %s từ %s\n", pos[0], from)
	default:
		list, err := svc.List()
		if err != nil {
			return err
		}
		for _, b := range list {
			mark := "  "
			if b.Current {
				mark = "* "
			}
			info := ""
			if b.Commit != nil {
				info = fmt.Sprintf("%s %s", b.Commit.ID.Short(), firstLine(b.Commit.Message))
			}
			if b.Ahead+b.Behind > 0 {
				info += fmt.Sprintf("  [↑%d ↓%d]", b.Ahead, b.Behind)
			}
			fmt.Fprintf(ctx.Out, "%s%-20s %s\n", mark, b.Name, info)
		}
	}
	return nil
}

type checkoutCmd struct{}

func (checkoutCmd) Name() string { return "checkout" }
func (checkoutCmd) Summary() string {
	return "Chuyển sang branch khác (ghi đè file DB, có backup)"
}
func (checkoutCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "checkout", "<branch> [-b] [--force]")
	create := fs.Bool("b", false, "tạo branch mới từ HEAD rồi chuyển sang")
	force := fs.Bool("force", false, "bỏ qua thay đổi chưa commit")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		fs.Usage()
		return fmt.Errorf("cần tên branch")
	}
	svc, err := ctx.App.Branches()
	if err != nil {
		return err
	}
	if *create {
		if err := svc.Create(pos[0], usecase.RevHead); err != nil {
			return err
		}
	}
	backup, err := svc.Checkout(pos[0], *force)
	if err != nil {
		return err
	}
	fmt.Fprintf(ctx.Out, "Đã chuyển sang branch %s\n", pos[0])
	if backup != "" {
		fmt.Fprintf(ctx.Out, "Bản sao lưu: %s\n", backup)
	}
	return nil
}

type tagCmd struct{}

func (tagCmd) Name() string    { return "tag" }
func (tagCmd) Summary() string { return "Liệt kê / gắn / xoá tag" }
func (tagCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "tag", "[tên [revision]] [-d tên]")
	del := fs.String("d", "", "xoá tag")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	svc, err := ctx.App.Branches()
	if err != nil {
		return err
	}
	switch {
	case *del != "":
		return svc.DeleteTag(*del)
	case len(pos) > 0:
		rev := usecase.RevHead
		if len(pos) > 1 {
			rev = pos[1]
		}
		return svc.Tag(pos[0], rev)
	}
	tags, err := svc.Tags()
	if err != nil {
		return err
	}
	for _, t := range tags {
		fmt.Fprintf(ctx.Out, "%-24s %s\n", t.Name, t.Target.Short())
	}
	return nil
}

// ---------------- restore / discard ----------------

type restoreCmd struct{}

func (restoreCmd) Name() string { return "restore" }
func (restoreCmd) Summary() string {
	return "Ghi nội dung một revision vào file DB (chưa commit)"
}
func (restoreCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "restore", "<revision>")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		fs.Usage()
		return fmt.Errorf("cần revision")
	}
	svc, err := ctx.App.Changes()
	if err != nil {
		return err
	}
	backup, err := svc.Restore(pos[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(ctx.Out, "Đã khôi phục DB về %s (bản sao lưu: %s). Dùng `dbgit commit` để lưu lại.\n", pos[0], backup)
	return nil
}

type discardCmd struct{}

func (discardCmd) Name() string { return "discard" }
func (discardCmd) Summary() string {
	return "Bỏ thay đổi chưa commit (toàn bộ hoặc theo bảng)"
}
func (discardCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "discard", "[bảng ...]")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	svc, err := ctx.App.Changes()
	if err != nil {
		return err
	}
	backup, err := svc.Discard(pos...)
	if err != nil {
		return err
	}
	fmt.Fprintf(ctx.Out, "Đã bỏ thay đổi (bản sao lưu: %s)\n", backup)
	return nil
}

// ---------------- export / compare / relations ----------------

type exportCmd struct{}

func (exportCmd) Name() string    { return "export" }
func (exportCmd) Summary() string { return "Xuất revision ra file .db, hoặc diff ra .sql" }
func (exportCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "export", "<revision> <out.db>   |   <từ> <đến> <out.sql>")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	ex, err := ctx.App.Exports()
	if err != nil {
		return err
	}
	switch {
	case len(pos) == 2 && !strings.HasSuffix(strings.ToLower(pos[1]), ".sql"):
		if err := ex.ExportDB(pos[0], pos[1]); err != nil {
			return err
		}
	case len(pos) == 3:
		f, err := os.Create(pos[2])
		if err != nil {
			return err
		}
		defer f.Close()
		if err := ex.ExportSQL(f, pos[0], pos[1]); err != nil {
			return err
		}
	default:
		fs.Usage()
		return fmt.Errorf("tham số không hợp lệ")
	}
	fmt.Fprintln(ctx.Out, "Đã xuất", pos[len(pos)-1])
	return nil
}

type compareCmd struct{}

func (compareCmd) Name() string    { return "compare" }
func (compareCmd) Summary() string { return "So sánh nhanh 2 file .db (không cần repo)" }
func (compareCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "compare", "<a.db> <b.db> [--table T] [--sql]")
	table := fs.String("table", "", "xem chi tiết dòng của bảng")
	limit := fs.Int("limit", 50, "số dòng tối đa")
	asSQL := fs.Bool("sql", false, "xuất SQL patch biến a thành b")
	impact := fs.Bool("impact", false, "phân tích ảnh hưởng")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		fs.Usage()
		return fmt.Errorf("cần 2 file")
	}
	svc := ctx.App.Compare()
	switch {
	case *asSQL:
		return svc.SQL(ctx.Out, pos[0], pos[1])
	case *table != "":
		p, err := svc.Rows(pos[0], pos[1], usecase.RowQuery{Table: *table, Limit: *limit, Impact: *impact})
		if err != nil {
			return err
		}
		printRows(ctx.Out, p)
		return nil
	}
	d, err := svc.Files(pos[0], pos[1], *impact)
	if err != nil {
		return err
	}
	printDiff(ctx.Out, d)
	return nil
}

type relationsCmd struct{}

func (relationsCmd) Name() string    { return "relations" }
func (relationsCmd) Summary() string { return "Xem quan hệ giữa các bảng đã phát hiện" }
func (relationsCmd) Run(ctx *Context, args []string) error {
	svc, err := ctx.App.SettingsSvc()
	if err != nil {
		return err
	}
	rels, err := svc.Relations()
	if err != nil {
		return err
	}
	for _, r := range rels {
		src := make([]string, len(r.Sources))
		for i, s := range r.Sources {
			src[i] = string(s)
		}
		extra := ""
		if r.Trigger != "" {
			extra = fmt.Sprintf(" · trigger %s (%s)", r.Trigger, r.Cascade)
		}
		if r.Disabled {
			extra += " · ĐÃ TẮT"
		}
		fmt.Fprintf(ctx.Out, "%-60s %3.0f%% [%s]%s\n", r.Describe(), r.Confidence*100, strings.Join(src, ","), extra)
	}
	return nil
}

// ---------------- ui ----------------

type uiCmd struct{}

func (uiCmd) Name() string { return "ui" }
func (uiCmd) Summary() string {
	return "Mở giao diện web (mặc định khi chạy không có lệnh)"
}
func (uiCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "ui", "[file.db | thư mục] [--port 7788] [--no-browser]")
	port := fs.Int("port", 7788, "cổng")
	noBrowser := fs.Bool("no-browser", false, "không tự mở trình duyệt")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	start := ctx.Cwd
	if len(pos) > 0 {
		start = pos[0]
	}
	if err := ctx.App.Open(start); err != nil && !usecase.IsNotRepo(err) {
		return err
	}
	return ctx.Serve(fmt.Sprintf("127.0.0.1:%d", *port), !*noBrowser)
}
