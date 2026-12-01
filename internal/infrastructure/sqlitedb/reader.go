package sqlitedb

import (
	"database/sql"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
)

// Gateway hiện thực usecase.DatabaseGateway.
type Gateway struct{}

// NewGateway tạo gateway.
func NewGateway() *Gateway { return &Gateway{} }

// Fingerprint dùng kích thước + thời gian sửa của file DB và file WAL.
func (g *Gateway) Fingerprint(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	fp := fmt.Sprintf("%d-%d", st.Size(), st.ModTime().UnixNano())
	if w, err := os.Stat(path + "-wal"); err == nil {
		fp += fmt.Sprintf("|%d-%d", w.Size(), w.ModTime().UnixNano())
	}
	return fp, nil
}

var withoutRowidRe = regexp.MustCompile(`(?is)\)\s*WITHOUT\s+ROWID\s*;?\s*$`)

// Read đọc toàn bộ DB thành snapshot.
func (g *Gateway) Read(path string, keys *domain.KeyResolver) (*domain.Snapshot, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	db, err := Open(path, true)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	conn := db
	snap := domain.NewSnapshot()
	if err := conn.QueryRow("PRAGMA user_version").Scan(&snap.UserVersion); err != nil {
		return nil, fmt.Errorf("không phải file SQLite hợp lệ: %w", err)
	}
	type master struct{ typ, name, tbl, sql string }
	rows, err := conn.Query(`SELECT type, name, tbl_name, COALESCE(sql,'') FROM sqlite_master ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	var items []master
	for rows.Next() {
		var m master
		if err := rows.Scan(&m.typ, &m.name, &m.tbl, &m.sql); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, m)
	}
	rows.Close()
	order := 0
	for _, m := range items {
		switch {
		case m.name == "sqlite_sequence":
			if err := readSeq(conn, snap); err != nil {
				return nil, err
			}
		case strings.HasPrefix(m.name, "sqlite_"):
		case m.typ == "table":
			if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(m.sql)), "CREATE VIRTUAL") {
				snap.Objects = append(snap.Objects, domain.SchemaObj{Type: "vtable", Name: m.name, Table: m.tbl, SQL: m.sql})
				continue
			}
			t, err := readTable(conn, m.name, m.sql, keys)
			if err != nil {
				return nil, fmt.Errorf("đọc bảng %s: %w", m.name, err)
			}
			t.Meta.Order = order
			order++
			snap.Tables[m.name] = t
		case m.sql != "": // index / trigger / view (bỏ autoindex không có sql)
			snap.Objects = append(snap.Objects, domain.SchemaObj{Type: m.typ, Name: m.name, Table: m.tbl, SQL: m.sql})
		}
	}
	return snap, nil
}

func readSeq(conn *sql.DB, snap *domain.Snapshot) error {
	rows, err := conn.Query(`SELECT name, seq FROM sqlite_sequence`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		var s int64
		if err := rows.Scan(&n, &s); err != nil {
			return err
		}
		snap.Seq[n] = s
	}
	return rows.Err()
}

func readTable(conn *sql.DB, name, createSQL string, keys *domain.KeyResolver) (*domain.TableSnap, error) {
	info := domain.TableInfo{Name: name}
	rows, err := conn.Query(`SELECT name, type, "notnull", dflt_value, pk FROM pragma_table_info(?)`, name)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c domain.Column
		var nn int
		var def sql.NullString
		if err := rows.Scan(&c.Name, &c.Type, &nn, &def, &c.PK); err != nil {
			rows.Close()
			return nil, err
		}
		c.NotNull = nn != 0
		if def.Valid {
			d := def.String
			c.Default = &d
		}
		info.Columns = append(info.Columns, c)
	}
	rows.Close()
	if info.UniqueIndexes, err = uniqueIndexes(conn, name); err != nil {
		return nil, err
	}
	info.WithoutRowid = withoutRowidRe.MatchString(createSQL)
	meta := &domain.TableMeta{Name: name, SQL: createSQL, Columns: info.Columns, WithoutRowid: info.WithoutRowid}
	meta.Key, meta.KeySource = keys.Resolve(info)
	meta.RowidKey = meta.KeySource == "rowid"
	if meta.ForeignKeys, err = foreignKeys(conn, name); err != nil {
		return nil, err
	}

	t := domain.NewTableSnap(meta)
	sel := make([]string, 0, len(meta.Columns)+1)
	rowidCol := ""
	if !meta.WithoutRowid {
		rowidCol = pickRowidAlias(meta)
		if rowidCol != "" {
			sel = append(sel, rowidCol)
		}
	}
	for _, c := range meta.Columns {
		expr := quoteIdent(c.Name)
		up := strings.ToUpper(c.Type)
		if strings.Contains(up, "DATE") || strings.Contains(up, "TIME") || strings.Contains(up, "BOOL") {
			// tránh driver tự chuyển kiểu theo khai báo cột; giữ nguyên giá trị lưu trữ
			expr = "CASE WHEN 1 THEN " + expr + " END"
		}
		sel = append(sel, expr)
	}
	q := "SELECT " + strings.Join(sel, ", ") + " FROM " + quoteIdent(name)
	data, err := conn.Query(q)
	if err != nil {
		return nil, err
	}
	defer data.Close()
	n := len(sel)
	buf := make([]any, n)
	ptrs := make([]any, n)
	for i := range buf {
		ptrs[i] = &buf[i]
	}
	off := 0
	if rowidCol != "" {
		off = 1
	}
	for data.Next() {
		if err := data.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := make(domain.Row, len(meta.Columns))
		for i := range meta.Columns {
			r[i] = domain.FromAny(buf[i+off])
		}
		var rowid int64
		hasID := false
		if rowidCol != "" {
			if v, ok := buf[0].(int64); ok {
				rowid, hasID = v, true
			}
		}
		t.AddRow(r, rowid, hasID)
	}
	return t, data.Err()
}

func pickRowidAlias(m *domain.TableMeta) string {
	for _, alias := range []string{"rowid", "_rowid_", "oid"} {
		if m.ColIndex(alias) < 0 {
			return alias
		}
	}
	return ""
}

func uniqueIndexes(conn *sql.DB, table string) ([][]string, error) {
	rows, err := conn.Query(`SELECT name, "unique", partial FROM pragma_index_list(?)`, table)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		var u, p int
		if err := rows.Scan(&n, &u, &p); err != nil {
			rows.Close()
			return nil, err
		}
		if u == 1 && p == 0 {
			names = append(names, n)
		}
	}
	rows.Close()
	var out [][]string
	for _, n := range names {
		cr, err := conn.Query(`SELECT name FROM pragma_index_info(?) ORDER BY seqno`, n)
		if err != nil {
			return nil, err
		}
		var cols []string
		ok := true
		for cr.Next() {
			var c sql.NullString
			if err := cr.Scan(&c); err != nil {
				cr.Close()
				return nil, err
			}
			if !c.Valid { // index trên biểu thức
				ok = false
			}
			cols = append(cols, c.String)
		}
		cr.Close()
		if ok && len(cols) > 0 {
			out = append(out, cols)
		}
	}
	return out, nil
}

func foreignKeys(conn *sql.DB, table string) ([]domain.ForeignKey, error) {
	rows, err := conn.Query(`SELECT id, "table", "from", COALESCE("to",'') FROM pragma_foreign_key_list(?) ORDER BY id, seq`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[int]*domain.ForeignKey{}
	var order []int
	for rows.Next() {
		var id int
		var t, from, to string
		if err := rows.Scan(&id, &t, &from, &to); err != nil {
			return nil, err
		}
		fk, ok := byID[id]
		if !ok {
			fk = &domain.ForeignKey{Table: t}
			byID[id] = fk
			order = append(order, id)
		}
		fk.FromCols = append(fk.FromCols, from)
		fk.ToCols = append(fk.ToCols, to)
	}
	var out []domain.ForeignKey
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out, rows.Err()
}
