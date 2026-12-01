package web

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/usecase"
)

func (s *Server) routes() {
	m := s.mux
	m.Handle("/", s.static())

	// repo
	m.HandleFunc("GET /api/repo", s.api(s.repoInfo))
	m.HandleFunc("POST /api/repo/open", s.api(s.repoOpen))
	m.HandleFunc("POST /api/repo/init", s.api(s.repoInit))
	m.HandleFunc("GET /api/fs", s.api(s.listDir))
	m.HandleFunc("POST /api/upload", s.api(s.upload))

	// thay đổi
	m.HandleFunc("GET /api/status", s.api(s.status))
	m.HandleFunc("GET /api/rows", s.api(s.rows))
	m.HandleFunc("POST /api/commit", s.api(s.commit))
	m.HandleFunc("POST /api/discard", s.api(s.discard))
	m.HandleFunc("POST /api/restore", s.api(s.restore))

	// lịch sử
	m.HandleFunc("GET /api/log", s.api(s.log))
	m.HandleFunc("GET /api/show", s.api(s.show))
	m.HandleFunc("GET /api/diff", s.api(s.diff))
	m.HandleFunc("GET /api/tables", s.api(s.tables))
	m.HandleFunc("GET /api/browse", s.api(s.browse))

	// branch / tag
	m.HandleFunc("GET /api/branches", s.api(s.branches))
	m.HandleFunc("POST /api/branches", s.api(s.createBranch))
	m.HandleFunc("DELETE /api/branches", s.api(s.deleteBranch))
	m.HandleFunc("POST /api/checkout", s.api(s.checkout))
	m.HandleFunc("GET /api/tags", s.api(s.tags))
	m.HandleFunc("POST /api/tags", s.api(s.createTag))
	m.HandleFunc("DELETE /api/tags", s.api(s.deleteTag))

	// merge
	m.HandleFunc("GET /api/merge", s.api(s.mergeView))
	m.HandleFunc("GET /api/merge/bases", s.api(s.mergeBases))
	m.HandleFunc("POST /api/merge/start", s.api(s.mergeStart))
	m.HandleFunc("POST /api/merge/resolve", s.api(s.mergeResolve))
	m.HandleFunc("POST /api/merge/unresolve", s.api(s.mergeUnresolve))
	m.HandleFunc("POST /api/merge/resolve-all", s.api(s.mergeResolveAll))
	m.HandleFunc("POST /api/merge/finish", s.api(s.mergeFinish))
	m.HandleFunc("POST /api/merge/abort", s.api(s.mergeAbort))

	// so sánh file
	m.HandleFunc("GET /api/compare", s.api(s.compare))
	m.HandleFunc("GET /api/compare/rows", s.api(s.compareRows))
	m.HandleFunc("GET /api/compare/sql", s.download(s.compareSQL))
	m.HandleFunc("POST /api/compare/preview", s.api(s.pickPreview))
	m.HandleFunc("POST /api/compare/apply", s.api(s.pickApply))

	// xuất
	m.HandleFunc("GET /api/export/sql", s.download(s.exportSQL))
	m.HandleFunc("POST /api/export/db", s.api(s.exportDB))

	// cấu hình
	m.HandleFunc("GET /api/settings", s.api(s.getSettings))
	m.HandleFunc("PUT /api/settings", s.api(s.putSettings))
	m.HandleFunc("GET /api/relations", s.api(s.relations))
	m.HandleFunc("POST /api/relations", s.api(s.setRelation))
	m.HandleFunc("DELETE /api/relations", s.api(s.resetRelation))
}

// ---------------- repo ----------------

type repoInfo struct {
	Opened  bool           `json:"opened"`
	Dir     string         `json:"dir,omitempty"`
	DB      string         `json:"db,omitempty"`
	Branch  string         `json:"branch,omitempty"`
	Head    *domain.Commit `json:"head,omitempty"`
	Merging bool           `json:"merging"`
	Cwd     string         `json:"cwd"`
	Sep     string         `json:"sep"`
}

func (s *Server) repoInfo(*http.Request) (any, error) {
	wd, _ := os.Getwd()
	info := repoInfo{Cwd: wd, Sep: string(filepath.Separator)}
	ws, err := s.app.Workspace()
	if err != nil {
		return info, nil
	}
	info.Opened, info.Dir, info.DB = true, ws.Dir(), ws.DBPath()
	info.Branch, _ = ws.Branch()
	info.Head, _ = ws.HeadCommit()
	if m, err := s.app.Merges(); err == nil {
		info.Merging = m.Active()
	}
	return info, nil
}

func (s *Server) repoOpen(r *http.Request) (any, error) {
	var in struct{ Path string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := s.app.Open(in.Path); err != nil {
		return nil, err
	}
	return s.repoInfo(r)
}

func (s *Server) repoInit(r *http.Request) (any, error) {
	var in struct{ Path, Author string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if _, err := s.app.Init(in.Path, in.Author); err != nil {
		return nil, err
	}
	return s.repoInfo(r)
}

type fsEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Dir   bool   `json:"dir"`
	Size  int64  `json:"size"`
	Repo  bool   `json:"repo,omitempty"`
	IsDB  bool   `json:"is_db,omitempty"`
	MTime string `json:"mtime,omitempty"`
}

// listDir: trình chọn file đơn giản (ứng dụng chạy local nên được phép duyệt ổ đĩa).
func (s *Server) listDir(r *http.Request) (any, error) {
	dir := q(r, "path")
	if dir == "" {
		dir, _ = os.Getwd()
	}
	if dir == "::drives" && runtime.GOOS == "windows" {
		var out []fsEntry
		for c := 'A'; c <= 'Z'; c++ {
			p := string(c) + `:\`
			if _, err := os.Stat(p); err == nil {
				out = append(out, fsEntry{Name: p, Path: p, Dir: true})
			}
		}
		return map[string]any{"path": "", "parent": "", "entries": out}, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, badRequest("đường dẫn không hợp lệ")
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, badRequest("không đọc được thư mục: %v", err)
	}
	out := []fsEntry{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(abs, e.Name())
		fe := fsEntry{Name: e.Name(), Path: p, Dir: e.IsDir(), Size: fi.Size(), MTime: fi.ModTime().Format("02/01/2006 15:04")}
		if !e.IsDir() {
			ext := strings.ToLower(filepath.Ext(e.Name()))
			fe.IsDB = ext == ".db" || ext == ".sqlite" || ext == ".sqlite3" || ext == ".db3"
			if !fe.IsDB {
				continue
			}
			if _, err := os.Stat(filepath.Join(abs, ".dbgit", "repo.db")); err == nil {
				fe.Repo = true
			}
		}
		out = append(out, fe)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Dir && !out[j].Dir })
	parent := filepath.Dir(abs)
	if parent == abs {
		parent = ""
		if runtime.GOOS == "windows" {
			parent = "::drives"
		}
	}
	return map[string]any{"path": abs, "parent": parent, "entries": out}, nil
}

// upload nhận file .db kéo-thả từ trình duyệt, lưu vào thư mục tạm.
func (s *Server) upload(r *http.Request) (any, error) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		return nil, badRequest("upload lỗi: %v", err)
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		return nil, badRequest("thiếu file")
	}
	defer f.Close()
	if s.uploadDir == "" {
		if s.uploadDir, err = os.MkdirTemp("", "dbgit-upload-"); err != nil {
			return nil, err
		}
	}
	name := filepath.Base(strings.ReplaceAll(hdr.Filename, "\\", "/"))
	dst := filepath.Join(s.uploadDir, name)
	out, err := os.Create(dst)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	if _, err := io.Copy(out, f); err != nil {
		return nil, err
	}
	return map[string]string{"path": dst, "name": name}, nil
}

// ---------------- thay đổi ----------------

func (s *Server) status(r *http.Request) (any, error) {
	svc, err := s.app.Changes()
	if err != nil {
		return nil, err
	}
	return svc.Status(qBool(r, "impact"))
}

func (s *Server) rows(r *http.Request) (any, error) {
	h, err := s.app.History()
	if err != nil {
		return nil, err
	}
	from, to := q(r, "from"), q(r, "to")
	if from == "" && to == "" {
		from, to = usecase.RevHead, usecase.RevWorking
	}
	return h.DiffRows(from, to, rowQuery(r))
}

func (s *Server) commit(r *http.Request) (any, error) {
	var in struct{ Message, Author string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	svc, err := s.app.Changes()
	if err != nil {
		return nil, err
	}
	return svc.Commit(in.Message, in.Author)
}

func (s *Server) discard(r *http.Request) (any, error) {
	var in struct{ Tables []string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	svc, err := s.app.Changes()
	if err != nil {
		return nil, err
	}
	b, err := svc.Discard(in.Tables...)
	return map[string]string{"backup": b}, err
}

func (s *Server) restore(r *http.Request) (any, error) {
	var in struct{ Rev string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	svc, err := s.app.Changes()
	if err != nil {
		return nil, err
	}
	b, err := svc.Restore(in.Rev)
	return map[string]string{"backup": b}, err
}

// ---------------- lịch sử ----------------

func (s *Server) log(r *http.Request) (any, error) {
	h, err := s.app.History()
	if err != nil {
		return nil, err
	}
	return h.Log(usecase.LogQuery{Rev: q(r, "rev"), Table: q(r, "table"), Search: q(r, "search"), Limit: qInt(r, "limit", 300)})
}

func (s *Server) show(r *http.Request) (any, error) {
	h, err := s.app.History()
	if err != nil {
		return nil, err
	}
	return h.Show(q(r, "rev"), qBool(r, "impact"))
}

func (s *Server) diff(r *http.Request) (any, error) {
	h, err := s.app.History()
	if err != nil {
		return nil, err
	}
	return h.Diff(q(r, "from"), q(r, "to"), qBool(r, "impact"))
}

func (s *Server) tables(r *http.Request) (any, error) {
	h, err := s.app.History()
	if err != nil {
		return nil, err
	}
	rev := q(r, "rev")
	if rev == "" {
		rev = usecase.RevHead
	}
	return h.Tables(rev)
}

func (s *Server) browse(r *http.Request) (any, error) {
	h, err := s.app.History()
	if err != nil {
		return nil, err
	}
	rev := q(r, "rev")
	if rev == "" {
		rev = usecase.RevHead
	}
	return h.Browse(rev, rowQuery(r), qBool(r, "blame"))
}

// ---------------- branch / tag ----------------

func (s *Server) branches(*http.Request) (any, error) {
	b, err := s.app.Branches()
	if err != nil {
		return nil, err
	}
	return b.List()
}

func (s *Server) createBranch(r *http.Request) (any, error) {
	var in struct{ Name, From string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	b, err := s.app.Branches()
	if err != nil {
		return nil, err
	}
	return nil, b.Create(in.Name, in.From)
}

func (s *Server) deleteBranch(r *http.Request) (any, error) {
	b, err := s.app.Branches()
	if err != nil {
		return nil, err
	}
	return nil, b.Delete(q(r, "name"))
}

func (s *Server) checkout(r *http.Request) (any, error) {
	var in struct {
		Name  string
		Force bool
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	b, err := s.app.Branches()
	if err != nil {
		return nil, err
	}
	backup, err := b.Checkout(in.Name, in.Force)
	return map[string]string{"backup": backup}, err
}

func (s *Server) tags(*http.Request) (any, error) {
	b, err := s.app.Branches()
	if err != nil {
		return nil, err
	}
	t, err := b.Tags()
	if t == nil {
		t = []domain.Ref{}
	}
	return t, err
}

func (s *Server) createTag(r *http.Request) (any, error) {
	var in struct{ Name, Rev string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	b, err := s.app.Branches()
	if err != nil {
		return nil, err
	}
	return nil, b.Tag(in.Name, in.Rev)
}

func (s *Server) deleteTag(r *http.Request) (any, error) {
	b, err := s.app.Branches()
	if err != nil {
		return nil, err
	}
	return nil, b.DeleteTag(q(r, "name"))
}

// ---------------- merge ----------------

func (s *Server) mergeView(r *http.Request) (any, error) {
	m, err := s.app.Merges()
	if err != nil {
		return nil, err
	}
	if !m.Active() {
		return map[string]bool{"active": false}, nil
	}
	return m.View(!qBool(r, "fast"))
}

func (s *Server) mergeBases(r *http.Request) (any, error) {
	m, err := s.app.Merges()
	if err != nil {
		return nil, err
	}
	return m.SuggestBases(q(r, "path"), 15)
}

func (s *Server) mergeStart(r *http.Request) (any, error) {
	var in struct{ Theirs, Base, File string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	m, err := s.app.Merges()
	if err != nil {
		return nil, err
	}
	target := in.Theirs
	if in.File != "" {
		target = "file:" + in.File
	}
	if target == "" {
		return nil, badRequest("chọn branch hoặc file để merge")
	}
	return m.StartMerge(target, in.Base, "")
}

func (s *Server) mergeResolve(r *http.Request) (any, error) {
	var in struct {
		ID     string
		Choice string
		Value  *domain.Value
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	m, err := s.app.Merges()
	if err != nil {
		return nil, err
	}
	return nil, m.Resolve(in.ID, in.Choice, in.Value)
}

func (s *Server) mergeUnresolve(r *http.Request) (any, error) {
	var in struct{ ID string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	m, err := s.app.Merges()
	if err != nil {
		return nil, err
	}
	return nil, m.Unresolve(in.ID)
}

func (s *Server) mergeResolveAll(r *http.Request) (any, error) {
	var in struct{ Choice, Table string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	m, err := s.app.Merges()
	if err != nil {
		return nil, err
	}
	n, err := m.ResolveAll(in.Choice, in.Table)
	return map[string]int{"resolved": n}, err
}

func (s *Server) mergeFinish(r *http.Request) (any, error) {
	var in struct{ Message string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	m, err := s.app.Merges()
	if err != nil {
		return nil, err
	}
	c, backup, err := m.Finish(in.Message, "")
	if err != nil {
		return nil, err
	}
	return map[string]any{"commit": c, "backup": backup}, nil
}

func (s *Server) mergeAbort(*http.Request) (any, error) {
	m, err := s.app.Merges()
	if err != nil {
		return nil, err
	}
	return nil, m.Abort()
}

// ---------------- so sánh / xuất ----------------

func (s *Server) compare(r *http.Request) (any, error) {
	a, b := q(r, "a"), q(r, "b")
	if a == "" || b == "" {
		return nil, badRequest("cần 2 file")
	}
	return s.app.Compare().Files(a, b, qBool(r, "impact"))
}

func (s *Server) compareRows(r *http.Request) (any, error) {
	return s.app.Compare().Rows(q(r, "a"), q(r, "b"), rowQuery(r))
}

// download bọc handler trả về file văn bản tải về.
func (s *Server) download(fn func(r *http.Request, w io.Writer) (string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		var buf bytes.Buffer
		name, err := fn(r, &buf)
		if err != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(statusOf(err))
			fmt.Fprintf(w, `{"error":%q}`, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/sql; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		_, _ = w.Write(buf.Bytes())
	}
}

func (s *Server) compareSQL(r *http.Request, w io.Writer) (string, error) {
	return "compare.sql", s.app.Compare().SQL(w, q(r, "a"), q(r, "b"))
}

func (s *Server) exportSQL(r *http.Request, w io.Writer) (string, error) {
	ex, err := s.app.Exports()
	if err != nil {
		return "", err
	}
	from, to := q(r, "from"), q(r, "to")
	return "dbgit-patch.sql", ex.ExportSQL(w, from, to)
}

func (s *Server) exportDB(r *http.Request) (any, error) {
	var in struct{ Rev, Out string }
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Out == "" {
		return nil, badRequest("cần đường dẫn file xuất")
	}
	ex, err := s.app.Exports()
	if err != nil {
		return nil, err
	}
	return map[string]string{"path": in.Out}, ex.ExportDB(in.Rev, in.Out)
}

// ---------------- cấu hình ----------------

func (s *Server) getSettings(*http.Request) (any, error) {
	svc, err := s.app.SettingsSvc()
	if err != nil {
		return nil, err
	}
	return svc.Get(), nil
}

func (s *Server) putSettings(r *http.Request) (any, error) {
	var in domain.Settings
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	svc, err := s.app.SettingsSvc()
	if err != nil {
		return nil, err
	}
	return nil, svc.Update(in)
}

func (s *Server) relations(*http.Request) (any, error) {
	svc, err := s.app.SettingsSvc()
	if err != nil {
		return nil, err
	}
	return svc.Relations()
}

func (s *Server) setRelation(r *http.Request) (any, error) {
	var in domain.RelationRule
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	svc, err := s.app.SettingsSvc()
	if err != nil {
		return nil, err
	}
	return nil, svc.SetRelation(in)
}

func (s *Server) resetRelation(r *http.Request) (any, error) {
	svc, err := s.app.SettingsSvc()
	if err != nil {
		return nil, err
	}
	return nil, svc.RemoveRelationRule(q(r, "id"))
}

// ---------------- chọn thay đổi từ B áp vào A ----------------

type pickReq struct {
	A, B   string
	Items  []usecase.PickItem
	Output string
}

func (s *Server) pickPreview(r *http.Request) (any, error) {
	var in pickReq
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return s.app.Compare().Preview(in.A, in.B, in.Items)
}

func (s *Server) pickApply(r *http.Request) (any, error) {
	var in pickReq
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return s.app.Compare().Apply(in.A, in.B, in.Items, in.Output)
}
