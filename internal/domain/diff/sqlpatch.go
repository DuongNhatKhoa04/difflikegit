package diff

import (
	"fmt"
	"io"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
)

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// WriteSQLPatch xuất diff thành script SQL áp được lên DB phía "cũ" để thành phía "mới".
// Trigger được tạm xoá rồi tạo lại để không gây xoá dây chuyền khi áp patch.
func WriteSQLPatch(w io.Writer, d *Result) error {
	p := func(format string, a ...any) { fmt.Fprintf(w, format, a...) }
	p("-- dbgit SQL patch\n-- %d bảng thay đổi\nPRAGMA foreign_keys=OFF;\nBEGIN TRANSACTION;\n\n", len(d.Tables))
	var triggers []domain.SchemaObj
	for _, o := range d.A.Objects {
		if o.Type == "trigger" {
			p("DROP TRIGGER IF EXISTS %s;\n", quoteIdent(o.Name))
		}
	}
	for _, o := range d.B.Objects {
		if o.Type == "trigger" {
			triggers = append(triggers, o)
		}
	}
	for _, td := range d.Tables {
		p("\n-- ===== %s (+%d ~%d -%d) =====\n", td.Name, td.Added, td.Modified, td.Removed)
		switch td.Status {
		case "removed":
			p("DROP TABLE IF EXISTS %s;\n", quoteIdent(td.Name))
			continue
		case "added":
			p("%s;\n", strings.TrimSuffix(strings.TrimSpace(td.NewSQL), ";"))
		default:
			if td.SchemaChanged {
				p("-- Cấu trúc bảng thay đổi.\n")
				for _, c := range td.AddedCols {
					col := td.New.Columns[td.New.ColIndex(c)]
					def := ""
					if col.Default != nil {
						def = " DEFAULT " + *col.Default
					}
					p("ALTER TABLE %s ADD COLUMN %s %s%s;\n", quoteIdent(td.Name), quoteIdent(c), col.Type, def)
				}
				for _, c := range td.RemovedCols {
					p("ALTER TABLE %s DROP COLUMN %s;\n", quoteIdent(td.Name), quoteIdent(c))
				}
			}
		}
		for _, part := range []struct {
			kind string
			keys []string
		}{{"del", td.DelKeys}, {"mod", td.ModKeys}, {"add", td.AddKeys}} {
			rcs, err := RowChanges(d, td, part.kind, part.keys)
			if err != nil {
				return err
			}
			for _, rc := range rcs {
				writeRowSQL(w, td, rc)
			}
		}
	}
	for _, od := range d.Objects {
		if od.Type == "trigger" {
			continue
		}
		switch od.Status {
		case "removed":
			p("DROP %s IF EXISTS %s;\n", strings.ToUpper(od.Type), quoteIdent(od.Name))
		case "modified":
			p("DROP %s IF EXISTS %s;\n%s;\n", strings.ToUpper(od.Type), quoteIdent(od.Name), od.NewSQL)
		case "added":
			p("%s;\n", od.NewSQL)
		}
	}
	p("\n")
	for _, t := range triggers {
		p("%s;\n", strings.TrimSuffix(strings.TrimSpace(t.SQL), ";"))
	}
	p("COMMIT;\n")
	return nil
}

func whereClause(m *domain.TableMeta, r domain.Row) string {
	var parts []string
	cols := m.Key
	if len(cols) == 0 {
		cols = m.ColNames()
	}
	for _, c := range cols {
		v := r[m.ColIndex(c)]
		if v.IsNull() {
			parts = append(parts, quoteIdent(c)+" IS NULL")
		} else {
			parts = append(parts, quoteIdent(c)+" = "+v.SQLLiteral())
		}
	}
	return strings.Join(parts, " AND ")
}

func writeRowSQL(w io.Writer, td *Table, rc Row) {
	t := quoteIdent(td.Name)
	if m := td.Meta(); m.RowidKey {
		id := domain.KeyLabel(rc.Key, false)
		switch rc.Kind {
		case "del":
			fmt.Fprintf(w, "DELETE FROM %s WHERE rowid = %s;\n", t, id)
		case "add":
			cols := []string{"rowid"}
			vals := []string{id}
			for i, c := range td.New.Columns {
				cols, vals = append(cols, quoteIdent(c.Name)), append(vals, rc.New[i].SQLLiteral())
			}
			fmt.Fprintf(w, "INSERT INTO %s (%s) VALUES (%s);\n", t, strings.Join(cols, ", "), strings.Join(vals, ", "))
		case "mod":
			var sets []string
			for _, c := range rc.Cells {
				sets = append(sets, quoteIdent(c.Col)+" = "+c.New.SQLLiteral())
			}
			if len(sets) > 0 {
				fmt.Fprintf(w, "UPDATE %s SET %s WHERE rowid = %s;\n", t, strings.Join(sets, ", "), id)
			}
		}
		return
	}
	switch rc.Kind {
	case "del":
		if td.Old.ContentKeyed() && !td.Old.WithoutRowid {
			fmt.Fprintf(w, "DELETE FROM %s WHERE rowid = (SELECT rowid FROM %s WHERE %s LIMIT 1);\n", t, t, whereClause(td.Old, rc.Old))
		} else {
			fmt.Fprintf(w, "DELETE FROM %s WHERE %s;\n", t, whereClause(td.Old, rc.Old))
		}
	case "add":
		cols := make([]string, len(td.New.Columns))
		vals := make([]string, len(td.New.Columns))
		for i, c := range td.New.Columns {
			cols[i], vals[i] = quoteIdent(c.Name), rc.New[i].SQLLiteral()
		}
		fmt.Fprintf(w, "INSERT INTO %s (%s) VALUES (%s);\n", t, strings.Join(cols, ", "), strings.Join(vals, ", "))
	case "mod":
		var sets []string
		for _, c := range rc.Cells {
			sets = append(sets, quoteIdent(c.Col)+" = "+c.New.SQLLiteral())
		}
		if len(sets) > 0 {
			fmt.Fprintf(w, "UPDATE %s SET %s WHERE %s;\n", t, strings.Join(sets, ", "), whereClause(td.New, rc.New))
		}
	}
}
