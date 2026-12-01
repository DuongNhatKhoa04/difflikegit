package relation

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
)

// ---------------- Theo tên cột + dữ liệu ----------------

// NameInferrer: cột tên dạng `<bảng>_id` / `<bảng>Id` được đối chiếu với dữ liệu thật của
// bảng cha. Nếu cột cha không duy nhất (vd. Bill.Id đánh số lại mỗi ngày) thì thử ghép thêm
// cặp cột ngày (Date/WorkingDay ↔ realday...) để tạo khoá ghép.
type NameInferrer struct{ MinMatch float64 }

var idSuffix = regexp.MustCompile(`(?i)^(.+?)_?id$`)

func (n NameInferrer) Infer(s *domain.Snapshot) []Relation {
	var out []Relation
	for _, child := range s.TableNames() {
		ct := s.Tables[child]
		for _, col := range ct.Meta.Columns {
			m := idSuffix.FindStringSubmatch(col.Name)
			if m == nil {
				continue
			}
			prefix := strings.ToLower(strings.Trim(m[1], "_"))
			if prefix == "" {
				continue
			}
			var best *Relation
			for _, parent := range s.TableNames() {
				if parent == child || !nameMatches(strings.ToLower(parent), prefix) {
					continue
				}
				if r := n.evaluate(s, child, col.Name, parent); r != nil {
					if lp := strings.ToLower(parent); lp == prefix || lp == prefix+"s" || lp == prefix+"es" {
						r.score += 0.02 // tên bảng trùng khớp hoàn toàn
					}
					best = better(best, r)
				}
			}
			if best != nil {
				out = append(out, *best)
			}
		}
	}
	return out
}

func nameMatches(table, prefix string) bool {
	switch {
	case table == prefix, table == prefix+"s", table == prefix+"es":
		return true
	case strings.HasSuffix(table, "_"+prefix):
		return true
	case len(prefix) >= 4 && (strings.HasPrefix(table, prefix) || strings.HasPrefix(prefix, table)):
		return true
	}
	return false
}

func isDateLike(name string) bool {
	l := strings.ToLower(name)
	return strings.Contains(l, "date") || strings.Contains(l, "day")
}

// evaluate tìm cột cha phù hợp nhất cho child.col trong bảng parent.
func (n NameInferrer) evaluate(s *domain.Snapshot, child, col, parent string) *Relation {
	ct, pt := s.Tables[child], s.Tables[parent]
	ci := ct.Meta.ColIndex(col)
	childVals := map[string]bool{}
	rows(ct, func(r domain.Row) {
		if k := r[ci].MatchKey(); !isNullRef(k) {
			childVals[k] = true
		}
	})
	var candidates []string
	if len(pt.Meta.Key) == 1 {
		candidates = append(candidates, pt.Meta.Key[0])
	}
	for _, c := range pt.Meta.Columns {
		if strings.EqualFold(c.Name, "id") && (len(candidates) == 0 || !strings.EqualFold(candidates[0], c.Name)) {
			candidates = append(candidates, c.Name)
		}
	}
	var best *Relation
	for _, pc := range candidates {
		if len(childVals) == 0 {
			if len(pt.Meta.Key) == 1 && pc == pt.Meta.Key[0] {
				best = better(best, &Relation{From: child, FromCols: []string{col}, To: parent, ToCols: []string{pc}, Sources: []Source{FromName}, Confidence: 0.3})
			}
			continue
		}
		pi := pt.Meta.ColIndex(pc)
		counts := map[string]int{}
		rows(pt, func(r domain.Row) {
			if k := r[pi].MatchKey(); k != "" {
				counts[k]++
			}
		})
		rate := matchRate(childVals, counts)
		if rate < n.MinMatch {
			continue
		}
		if dupRatio(counts) == 0 {
			best = better(best, &Relation{From: child, FromCols: []string{col}, To: parent, ToCols: []string{pc}, Sources: []Source{FromName}, Confidence: rate})
			continue
		}
		// Cột cha không duy nhất → thử khoá ghép với cột ngày.
		if r := n.composite(ct, pt, col, pc); r != nil {
			best = better(best, r)
		}
	}
	return best
}

func (n NameInferrer) composite(ct, pt *domain.TableSnap, col, pc string) *Relation {
	var best *Relation
	for _, cd := range ct.Meta.Columns {
		if !isDateLike(cd.Name) {
			continue
		}
		for _, pd := range pt.Meta.Columns {
			if !isDateLike(pd.Name) {
				continue
			}
			ci := colIndexes(ct.Meta, []string{col, cd.Name})
			pi := colIndexes(pt.Meta, []string{pc, pd.Name})
			child := map[string]bool{}
			rows(ct, func(r domain.Row) {
				if isNullRef(r[ci[0]].MatchKey()) {
					return
				}
				if k := tupleKey(r, ci); k != "" {
					child[k] = true
				}
			})
			if len(child) == 0 {
				continue
			}
			parent := map[string]int{}
			rows(pt, func(r domain.Row) {
				if k := tupleKey(r, pi); k != "" {
					parent[k]++
				}
			})
			rate := matchRate(child, parent)
			if rate < n.MinMatch || dupRatio(parent) > 0.01 {
				continue
			}
			best = better(best, &Relation{From: ct.Meta.Name, FromCols: []string{col, cd.Name}, To: pt.Meta.Name,
				ToCols: []string{pc, pd.Name}, Sources: []Source{FromName}, Confidence: rate})
		}
	}
	return best
}

// better chọn ứng viên điểm cao hơn. Điểm = tỉ lệ khớp + thưởng:
//   - cột cha tên đúng là "id" (+0.05): `bill_id` → Bill.Id hợp lý hơn Bill.table_id,
//     vì số nhỏ (1..70) thường khớp ngẫu nhiên với một khoá tự tăng lớn.
//
// isNullRef: giá trị tham chiếu "rỗng" (NULL, 0, số âm như -1/-11 dùng làm cờ).
func isNullRef(k string) bool {
	if k == "" {
		return true
	}
	if n, err := strconv.ParseInt(k, 10, 64); err == nil && n <= 0 {
		return true
	}
	return false
}

func better(a, b *Relation) *Relation {
	if b != nil && b.score == 0 {
		b.score = b.Confidence
		if strings.EqualFold(b.ToCols[0], "id") {
			b.score += 0.05
		}
	}
	if a == nil || (b != nil && b.score > a.score) {
		return b
	}
	return a
}

func matchRate(child map[string]bool, parent map[string]int) float64 {
	if len(child) == 0 {
		return 0
	}
	hit := 0
	for k := range child {
		if parent[k] > 0 {
			hit++
		}
	}
	return float64(hit) / float64(len(child))
}

func dupRatio(counts map[string]int) float64 {
	if len(counts) == 0 {
		return 0
	}
	dup := 0
	for _, c := range counts {
		if c > 1 {
			dup++
		}
	}
	return float64(dup) / float64(len(counts))
}

// ---------------- Theo trigger ----------------

// TriggerInferrer đọc trigger dạng
//
//	CREATE TRIGGER x BEFORE DELETE ON Parent BEGIN DELETE FROM Child WHERE c = old.p; END
//
// để biết thao tác trên bảng cha sẽ tự động sửa bảng con.
type TriggerInferrer struct{}

var (
	trigHead = regexp.MustCompile(`(?is)CREATE\s+(?:TEMP\w*\s+)?TRIGGER\s+(?:IF\s+NOT\s+EXISTS\s+)?["\x60\[]?(\w+)["\x60\]]?.*?\b(DELETE|INSERT|UPDATE)\b(?:\s+OF\s+[^O]+?)?\s+ON\s+["\x60\[]?(\w+)["\x60\]]?`)
	trigStmt = regexp.MustCompile(`(?is)\b(DELETE\s+FROM|UPDATE)\s+["\x60\[]?(\w+)["\x60\]]?(.*?)(?:;|\bEND\b)`)
	trigCond = regexp.MustCompile(`(?i)["\x60\[]?(\w+)["\x60\]]?\s*=\s*(?:old|new)\.["\x60\[]?(\w+)`)
)

func (TriggerInferrer) Infer(s *domain.Snapshot) []Relation {
	var out []Relation
	for _, o := range s.Objects {
		if o.Type != "trigger" {
			continue
		}
		h := trigHead.FindStringSubmatch(o.SQL)
		if h == nil {
			continue
		}
		name, event, parent := h[1], strings.ToLower(h[2]), h[3]
		if event == "insert" {
			continue // chỉ quan tâm trigger khi xoá/sửa bảng cha
		}
		body := o.SQL[strings.Index(strings.ToUpper(o.SQL), "BEGIN")+5:]
		for _, st := range trigStmt.FindAllStringSubmatch(body, -1) {
			target := st[2]
			var fromCols, toCols []string
			for _, c := range trigCond.FindAllStringSubmatch(st[3], -1) {
				fromCols = append(fromCols, c[1])
				toCols = append(toCols, c[2])
			}
			if len(fromCols) == 0 {
				continue
			}
			pt, ct := s.Table(parent), s.Table(target)
			if pt != nil {
				parent = pt.Meta.Name
			}
			if ct != nil {
				target = ct.Meta.Name
			}
			action := "update"
			if strings.HasPrefix(strings.ToUpper(st[1]), "DELETE") {
				action = "delete"
			}
			out = append(out, Relation{From: target, FromCols: fromCols, To: parent, ToCols: toCols,
				Sources: []Source{FromTrigger}, Confidence: 1, Trigger: name, Cascade: action})
		}
	}
	return out
}

// ---------------- FOREIGN KEY khai báo ----------------

// ForeignKeyInferrer dùng FOREIGN KEY khai báo trong schema.
type ForeignKeyInferrer struct{}

func (ForeignKeyInferrer) Infer(s *domain.Snapshot) []Relation {
	var out []Relation
	for _, name := range s.TableNames() {
		for _, fk := range s.Tables[name].Meta.ForeignKeys {
			to := fk.ToCols
			if len(to) == 0 || to[0] == "" {
				if pt := s.Table(fk.Table); pt != nil {
					to = pt.Meta.Key
				}
			}
			out = append(out, Relation{From: name, FromCols: fk.FromCols, To: fk.Table, ToCols: to,
				Sources: []Source{FromForeignKey}, Confidence: 1})
		}
	}
	return out
}
