package usecase_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
	"github.com/duongnhatkhoa04/difflikegit/internal/domain/relation"
	"github.com/duongnhatkhoa04/difflikegit/internal/infrastructure/sqlitedb"
	"github.com/duongnhatkhoa04/difflikegit/internal/infrastructure/store"
	"github.com/duongnhatkhoa04/difflikegit/internal/usecase"
)

// Schema mô phỏng DB POS: Bill.Id đánh số lại mỗi ngày (khoá thật là table_id),
// Turn trỏ về Bill bằng (Bill_Id, WorkingDay), trigger xoá dây chuyền, bảng không khoá.
const posSchema = `
CREATE TABLE Account (Id INTEGER NOT NULL UNIQUE, FirstName TEXT, PRIMARY KEY(Id));
CREATE TABLE Bill (Id INTEGER NOT NULL, Service REAL NOT NULL DEFAULT 0.0, Note TEXT, realday TEXT, table_id INTEGER PRIMARY KEY AUTOINCREMENT);
CREATE TABLE Employee_Total (Id INTEGER NOT NULL UNIQUE, Price REAL, Account_Id INTEGER NOT NULL, PRIMARY KEY(Id));
CREATE TABLE Turn (Id INTEGER NOT NULL UNIQUE, Price REAL, Account_Id INTEGER, Bill_Id INTEGER, WorkingDay TEXT, Total_Id INTEGER, PRIMARY KEY(Id));
CREATE TABLE Info (name TEXT NOT NULL, device TEXT);
CREATE TRIGGER delete_turn BEFORE DELETE ON Employee_Total BEGIN DELETE from Turn WHERE Total_Id = old.Id; END;
`

func newPOS(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "Nail_Data.db")
	db := openRW(t, path)
	defer db.Close()
	exec(t, db, posSchema)
	exec(t, db, `INSERT INTO Account VALUES (1,'Tina'),(2,'Paul')`)
	tid := 0
	for day := 1; day <= 3; day++ {
		for n := 1; n <= 5; n++ { // số bill 1..5 lặp lại mỗi ngày
			tid++
			date := "11/0" + string(rune('0'+day)) + "/2026"
			exec(t, db, `INSERT INTO Bill(Id,Service,Note,realday,table_id) VALUES (?,?,?,?,?)`, n, 10.0*float64(n), `{"note":"","tax":0.0,"card":{"1":"1.00"}}`, date, tid)
			exec(t, db, `INSERT INTO Employee_Total VALUES (?,?,?)`, tid, 10.0, 1+tid%2)
			exec(t, db, `INSERT INTO Turn VALUES (?,?,?,?,?,?)`, tid, 10.0, 1+tid%2, n, date, tid)
		}
	}
	exec(t, db, `INSERT INTO Info VALUES ('Shop','POS-1'),('Shop','POS-1')`)
	return path
}

func openRW(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sqlitedb.Open(path, false)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func edit(t *testing.T, path string, stmts ...string) {
	t.Helper()
	db := openRW(t, path)
	defer db.Close()
	for _, s := range stmts {
		exec(t, db, s)
	}
}

func newApp() *usecase.App {
	return usecase.NewApp(usecase.Deps{DB: sqlitedb.NewGateway(), Backup: sqlitedb.FileBackup{Keep: 5}, Storage: store.NewFactory()})
}

// ok dừng test nếu có lỗi.
func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestWorkflow(t *testing.T) {
	path := newPOS(t)
	app := newApp()
	defer app.Close()
	first, err := app.Init(path, "tester")
	ok(t, err)
	if first.Stats.Rows != 2+15*3+2 {
		t.Fatalf("rows=%d", first.Stats.Rows)
	}
	changes, err := app.Changes()
	ok(t, err)

	// --- sửa DB: JSON, xoá dòng có trigger, thêm dòng ---
	edit(t, path,
		`UPDATE Bill SET Note='{"note":"vip","tax":1.5,"card":{"1":"1.00"}}' WHERE table_id=15`,
		`DELETE FROM Employee_Total WHERE Id=3`, // trigger xoá Turn 3
		`INSERT INTO Account VALUES (3,'Mai')`)
	st, err := changes.Status(true)
	ok(t, err)
	if st.Clean || st.Diff.Added != 1 || st.Diff.Modified != 1 || st.Diff.Removed != 2 {
		t.Fatalf("status sai: +%d ~%d -%d", st.Diff.Added, st.Diff.Modified, st.Diff.Removed)
	}
	page, err := changes.Rows(usecase.RowQuery{Table: "Bill", Impact: true})
	ok(t, err)
	var noteCell *usecase.CellView
	for i, c := range page.Rows[0].Cells {
		if c.Col == "Note" {
			noteCell = &page.Rows[0].Cells[i]
		}
	}
	if noteCell == nil || !noteCell.IsJSON || len(noteCell.JSON) != 2 {
		t.Fatalf("JSON diff sai: %+v", noteCell)
	}
	et, err := changes.Rows(usecase.RowQuery{Table: "Employee_Total", Impact: true})
	ok(t, err)
	if !hasMessage(et.Rows[0].Impact, "Trigger delete_turn đã xoá kèm 1 dòng Turn") {
		t.Fatalf("thiếu phân tích trigger: %+v", et.Rows[0].Impact)
	}
	c1, err := changes.Commit("máy 1", "")
	ok(t, err)

	// --- quan hệ: phải nhận ra khoá ghép (Bill_Id, WorkingDay) → (Id, realday) ---
	settings, err := app.SettingsSvc()
	ok(t, err)
	rels, err := settings.Relations()
	ok(t, err)
	if !hasRelation(rels, "Turn(Bill_Id, WorkingDay) → Bill(Id, realday)") || !hasRelation(rels, "Turn(Total_Id) → Employee_Total(Id)") {
		t.Fatalf("quan hệ sai: %v", describe(rels))
	}

	// --- branch + checkout ghi lại DB, đọc lại phải giống hệt ---
	br, err := app.Branches()
	ok(t, err)
	ok(t, br.Create("may-2", first.ID.Short()))
	_, err = br.Checkout("may-2", false)
	ok(t, err)
	assertClean(t, changes, "sau checkout")
	assertTrigger(t, path)
	edit(t, path,
		`UPDATE Bill SET Note='{"note":"","tax":0.0,"card":{"1":"1.00","2":"5.00"}}', Service=99 WHERE table_id=15`,
		`INSERT INTO Account VALUES (3,'Lan')`)
	_, err = changes.Commit("máy 2", "")
	ok(t, err)
	_, err = br.Checkout("main", false)
	ok(t, err)

	// --- merge: JSON gộp theo key, Account 3 trùng khoá ---
	m, err := app.Merges()
	ok(t, err)
	out, err := m.StartMerge("may-2", "", "")
	ok(t, err)
	if out.Status != "merging" || out.View.Total != 1 || out.View.Stats.JSONMerged != 1 {
		t.Fatalf("merge: %+v", out.View)
	}
	cf := out.View.Conflicts[0]
	if cf.Kind != "add_add" || cf.NewKey != 4 {
		t.Fatalf("conflict sai: %+v", cf)
	}
	ok(t, m.Resolve(cf.ID, "both", nil))
	mc, _, err := m.Finish("", "")
	ok(t, err)
	if len(mc.Parents) != 2 || mc.Parents[0] != c1.ID {
		t.Fatalf("merge commit sai: %+v", mc)
	}
	db := openRW(t, path)
	defer db.Close()
	var note string
	var service float64
	ok(t, db.QueryRow(`SELECT Note, Service FROM Bill WHERE table_id=15`).Scan(&note, &service))
	if note != `{"note":"vip","tax":1.5,"card":{"1":"1.00","2":"5.00"}}` || service != 99 {
		t.Fatalf("Bill sau merge: %s %v", note, service)
	}
	var n int
	ok(t, db.QueryRow(`SELECT count(*) FROM Account WHERE Id IN (3,4)`).Scan(&n))
	if n != 2 {
		t.Fatal("giữ cả hai Account phải tạo Id 4")
	}
	assertClean(t, changes, "sau merge")

	// --- lịch sử, SQL patch ---
	hist, err := app.History()
	ok(t, err)
	log, err := hist.Log(usecase.LogQuery{})
	ok(t, err)
	if len(log) != 4 {
		t.Fatalf("log có %d commit", len(log))
	}
	ex, err := app.Exports()
	ok(t, err)
	var sb strings.Builder
	ok(t, ex.ExportSQL(&sb, first.ID.Short(), "HEAD"))
	if !strings.Contains(sb.String(), "DROP TRIGGER") || !strings.Contains(sb.String(), `INSERT INTO "Account"`) {
		t.Fatal("SQL patch thiếu nội dung")
	}
}

func TestMergeFileWithSuggestedBase(t *testing.T) {
	path := newPOS(t)
	other := filepath.Join(t.TempDir(), "copy.db")
	data, err := os.ReadFile(path)
	ok(t, err)
	ok(t, os.WriteFile(other, data, 0o644))
	app := newApp()
	defer app.Close()
	_, err = app.Init(path, "t")
	ok(t, err)
	edit(t, path, `UPDATE Account SET FirstName='Tina M' WHERE Id=1`)
	changes, err := app.Changes()
	ok(t, err)
	_, err = changes.Commit("sửa tên", "")
	ok(t, err)
	edit(t, other, `INSERT INTO Account VALUES (9,'May2')`) // bản sao ở máy khác
	m, err := app.Merges()
	ok(t, err)
	out, err := m.StartMerge("file:"+other, "", "")
	ok(t, err)
	if out.Status != "merging" || out.View.Total != 0 || out.View.Base == "" {
		t.Fatalf("merge file: %+v", out.View)
	}
	_, _, err = m.Finish("", "")
	ok(t, err)
	db := openRW(t, path)
	defer db.Close()
	var name string
	var n int
	ok(t, db.QueryRow(`SELECT FirstName FROM Account WHERE Id=1`).Scan(&name))
	ok(t, db.QueryRow(`SELECT count(*) FROM Account WHERE Id=9`).Scan(&n))
	if name != "Tina M" || n != 1 {
		t.Fatalf("merge file sai: %q %d", name, n)
	}
}

func TestDirtyGuard(t *testing.T) {
	path := newPOS(t)
	app := newApp()
	defer app.Close()
	_, err := app.Init(path, "t")
	ok(t, err)
	br, err := app.Branches()
	ok(t, err)
	ok(t, br.Create("x", "HEAD"))
	edit(t, path, `DELETE FROM Info`)
	if _, err := br.Checkout("x", false); !errors.Is(err, domain.ErrDirty) {
		t.Fatalf("phải từ chối khi DB có thay đổi chưa commit, err=%v", err)
	}
}

func assertClean(t *testing.T, c *usecase.ChangesService, when string) {
	t.Helper()
	st, err := c.Status(false)
	ok(t, err)
	if !st.Clean {
		t.Fatalf("%s: DB phải khớp commit, khác ở %d bảng", when, len(st.Diff.Tables))
	}
}

func assertTrigger(t *testing.T, path string) {
	t.Helper()
	db := openRW(t, path)
	defer db.Close()
	var n int
	db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='trigger'`).Scan(&n)
	if n != 1 {
		t.Fatal("trigger phải được giữ sau khi ghi DB")
	}
}

func hasMessage(effects []relation.Effect, msg string) bool {
	for _, e := range effects {
		if e.Message == msg {
			return true
		}
	}
	return false
}

func hasRelation(rels []relation.Relation, desc string) bool {
	for _, r := range rels {
		if r.Describe() == desc {
			return true
		}
	}
	return false
}

func describe(rels []relation.Relation) []string {
	var out []string
	for _, r := range rels {
		out = append(out, r.Describe())
	}
	return out
}

// Bảng không khai báo khoá (như Service.description): sửa nội dung phải hiện là "sửa 1 dòng"
// với thay đổi theo từng trường JSON, không phải xoá + thêm; merge phải gộp được theo trường.
func TestTableWithoutKeyUsesRowid(t *testing.T) {
	path := newPOS(t)
	edit(t, path, `CREATE TABLE Service (description TEXT)`,
		`INSERT INTO Service VALUES ('[{"name":"WAXING","price":0.0},{"name":"Dip","price":0.0}]')`)
	app := newApp()
	defer app.Close()
	_, err := app.Init(path, "t")
	ok(t, err)
	edit(t, path, `UPDATE Service SET description='[{"name":"WAXING","price":0.0},{"name":"Acrylic","price":5.0},{"name":"Dip","price":0.0}]'`)
	changes, err := app.Changes()
	ok(t, err)
	page, err := changes.Rows(usecase.RowQuery{Table: "Service"})
	ok(t, err)
	if page.Total != 1 || page.Rows[0].Kind != "mod" {
		t.Fatalf("phải là 1 dòng sửa, có %d dòng kind=%s", page.Total, page.Rows[0].Kind)
	}
	if js := page.Rows[0].Cells[0].JSON; len(js) != 1 || js[0].Path != "[name=Acrylic]" || js[0].Op != "add" {
		t.Fatalf("JSON diff: %+v", js)
	}
	_, err = changes.Commit("thêm Acrylic", "")
	ok(t, err)

	// merge: 2 máy sửa 2 dịch vụ khác nhau trong cùng ô → tự gộp, vẫn 1 dòng
	br, err := app.Branches()
	ok(t, err)
	ok(t, br.Create("may-2", "HEAD~1"))
	_, err = br.Checkout("may-2", false)
	ok(t, err)
	edit(t, path, `UPDATE Service SET description='[{"name":"WAXING","price":0.0},{"name":"Dip","price":9.0}]'`)
	_, err = changes.Commit("Dip 9", "")
	ok(t, err)
	_, err = br.Checkout("main", false)
	ok(t, err)
	m, err := app.Merges()
	ok(t, err)
	out, err := m.StartMerge("may-2", "", "")
	ok(t, err)
	if out.View.Total != 0 {
		t.Fatalf("không được có conflict: %+v", out.View.Conflicts)
	}
	_, _, err = m.Finish("", "")
	ok(t, err)
	db := openRW(t, path)
	defer db.Close()
	var n int
	var desc string
	ok(t, db.QueryRow(`SELECT count(*), max(description) FROM Service`).Scan(&n, &desc))
	if n != 1 || desc != `[{"name":"WAXING","price":0.0},{"name":"Acrylic","price":5.0},{"name":"Dip","price":9.0}]` {
		t.Fatalf("Service sau merge: %d dòng, %s", n, desc)
	}
}

// Chọn lấy một phần thay đổi từ B áp vào A (không cần repo).
func TestPickFromOtherFile(t *testing.T) {
	a := newPOS(t)
	b := filepath.Join(t.TempDir(), "b.db")
	data, err := os.ReadFile(a)
	ok(t, err)
	ok(t, os.WriteFile(b, data, 0o644))
	edit(t, b,
		`INSERT INTO Account VALUES (7,'Mới 1'),(8,'Mới 2')`,
		`UPDATE Bill SET Service=999, Note='{"note":"B","tax":9.9,"card":{"1":"1.00"}}' WHERE table_id=1`,
		`DELETE FROM Info`)
	app := newApp()
	svc := app.Compare()
	page, err := svc.Rows(a, b, usecase.RowQuery{Table: "Account"})
	ok(t, err)
	var id7 string
	for _, r := range page.Rows {
		if r.Key == "7" {
			id7 = r.ID
		}
	}
	bill, err := svc.Rows(a, b, usecase.RowQuery{Table: "Bill"})
	ok(t, err)
	items := []usecase.PickItem{
		{Table: "Account", ID: id7}, // chỉ thêm Account 7
		{Table: "Bill", ID: bill.Rows[0].ID, Col: "Note", Paths: []string{"tax"}}, // chỉ trường tax
		{Table: "Info"}, // cả bảng
	}
	pv, err := svc.Preview(a, b, items)
	ok(t, err)
	if pv.Report.Added != 1 || pv.Report.Modified != 1 || pv.Report.Removed != 2 {
		t.Fatalf("preview: %+v", pv.Report)
	}
	res, err := svc.Apply(a, b, items, "")
	ok(t, err)
	if res.Backup == "" {
		t.Fatal("phải sao lưu A trước khi ghi")
	}
	db := openRW(t, a)
	defer db.Close()
	var n7, n8, nInfo int
	var service float64
	var note string
	ok(t, db.QueryRow(`SELECT count(*) FROM Account WHERE Id=7`).Scan(&n7))
	ok(t, db.QueryRow(`SELECT count(*) FROM Account WHERE Id=8`).Scan(&n8))
	ok(t, db.QueryRow(`SELECT count(*) FROM Info`).Scan(&nInfo))
	ok(t, db.QueryRow(`SELECT Service, Note FROM Bill WHERE table_id=1`).Scan(&service, &note))
	if n7 != 1 || n8 != 0 || nInfo != 0 || service != 10 || note != `{"note":"","tax":9.9,"card":{"1":"1.00"}}` {
		t.Fatalf("kết quả sai: n7=%d n8=%d info=%d service=%v note=%s", n7, n8, nInfo, service, note)
	}
	assertTrigger(t, a)
}
