package store

import (
	"bytes"
	"compress/zlib"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain"
)

// Loại object trong kho.
const (
	kindRow  = 0 // dòng thô
	kindTree = 1
	kindRoot = 2
	kindZRow = 3 // dòng nén zlib (dòng lớn, vd. JSON)
)

// zThreshold: dòng lớn hơn ngưỡng này được nén.
const zThreshold = 96

// SnapshotStore lưu snapshot content-addressed: mỗi dòng/cây bảng chỉ lưu một lần,
// nên nhiều commit của cùng một DB chỉ tốn thêm dung lượng cho phần thay đổi.
type SnapshotStore struct{ db *sql.DB }

type rootDoc struct {
	Tables      []rootTable        `json:"tables"`
	Objects     []domain.SchemaObj `json:"objects"`
	UserVersion int64              `json:"user_version"`
	Seq         map[string]int64   `json:"seq,omitempty"`
}

type rootTable struct {
	Meta *domain.TableMeta `json:"meta"`
	Tree string            `json:"tree"`
}

// Save ghi snapshot và trả về hash gốc.
func (s *SnapshotStore) Save(snap *domain.Snapshot) (domain.Hash, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return domain.Hash{}, err
	}
	defer tx.Rollback()
	ins, err := tx.Prepare(`INSERT OR IGNORE INTO objects(hash, kind, data) VALUES (?, ?, ?)`)
	if err != nil {
		return domain.Hash{}, err
	}
	defer ins.Close()
	doc := rootDoc{Objects: snap.Objects, UserVersion: snap.UserVersion, Seq: snap.Seq}
	for _, name := range snap.TableNames() {
		t := snap.Tables[name]
		for h, r := range t.Rows {
			kind, data := kindRow, domain.EncodeRow(r)
			if len(data) > zThreshold {
				z, err := compress(data)
				if err != nil {
					return domain.Hash{}, err
				}
				if len(z) < len(data) {
					kind, data = kindZRow, z
				}
			}
			if _, err := ins.Exec(h[:], kind, data); err != nil {
				return domain.Hash{}, err
			}
		}
		tree, err := compress(encodeTree(t))
		if err != nil {
			return domain.Hash{}, err
		}
		th := domain.HashBytes(tree)
		if _, err := ins.Exec(th[:], kindTree, tree); err != nil {
			return domain.Hash{}, err
		}
		doc.Tables = append(doc.Tables, rootTable{Meta: t.Meta, Tree: th.Hex()})
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return domain.Hash{}, err
	}
	root, err := compress(raw)
	if err != nil {
		return domain.Hash{}, err
	}
	rh := domain.HashBytes(root)
	if _, err := ins.Exec(rh[:], kindRoot, root); err != nil {
		return domain.Hash{}, err
	}
	return rh, tx.Commit()
}

// Load nạp snapshot; dòng được nạp lười qua loader khi cần.
func (s *SnapshotStore) Load(root domain.Hash) (*domain.Snapshot, error) {
	raw, err := s.object(root)
	if err != nil {
		return nil, fmt.Errorf("snapshot %s: %w", root.Hex()[:8], err)
	}
	data, err := decompress(raw)
	if err != nil {
		return nil, err
	}
	var doc rootDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	snap := domain.NewSnapshot()
	snap.Objects, snap.UserVersion = doc.Objects, doc.UserVersion
	for k, v := range doc.Seq {
		snap.Seq[k] = v
	}
	for _, rt := range doc.Tables {
		th, err := parseHash(rt.Tree)
		if err != nil {
			return nil, err
		}
		raw, err := s.object(th)
		if err != nil {
			return nil, fmt.Errorf("cây bảng %s: %w", rt.Meta.Name, err)
		}
		tree, err := decompress(raw)
		if err != nil {
			return nil, err
		}
		t := domain.NewTableSnap(rt.Meta)
		t.Loader = s.loadRow
		if err := decodeTree(tree, t); err != nil {
			return nil, fmt.Errorf("cây bảng %s: %w", rt.Meta.Name, err)
		}
		snap.Tables[rt.Meta.Name] = t
	}
	return snap, nil
}

func (s *SnapshotStore) object(h domain.Hash) ([]byte, error) {
	var data []byte
	var kind int
	if err := s.db.QueryRow(`SELECT kind, data FROM objects WHERE hash = ?`, h[:]).Scan(&kind, &data); err != nil {
		return nil, notFound(err)
	}
	if kind == kindZRow {
		return decompress(data)
	}
	return data, nil
}

func (s *SnapshotStore) loadRow(h domain.Hash) (domain.Row, error) {
	data, err := s.object(h)
	if err != nil {
		return nil, fmt.Errorf("dòng %s: %w", h.Hex()[:8], err)
	}
	return domain.DecodeRow(data)
}

func parseHash(s string) (domain.Hash, error) {
	var h domain.Hash
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != len(h) {
		return h, fmt.Errorf("hash hỏng: %q", s)
	}
	copy(h[:], b)
	return h, nil
}

// encodeTree: các entry sắp theo khoá: [len key][key][hash 20][flag][rowid varint]
func encodeTree(t *domain.TableSnap) []byte {
	keys := make([]string, 0, len(t.Entries))
	for k := range t.Entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b []byte
	for _, k := range keys {
		e := t.Entries[k]
		b = binary.AppendUvarint(b, uint64(len(k)))
		b = append(b, k...)
		b = append(b, e.Hash[:]...)
		if e.HasID {
			b = append(b, 1)
			b = binary.AppendVarint(b, e.Rowid)
		} else {
			b = append(b, 0)
		}
	}
	return b
}

func decodeTree(b []byte, t *domain.TableSnap) error {
	for len(b) > 0 {
		l, n := binary.Uvarint(b)
		if n <= 0 || uint64(len(b)-n) < l+21 {
			return errors.New("dữ liệu cây hỏng")
		}
		b = b[n:]
		key := string(b[:l])
		b = b[l:]
		var e domain.Entry
		copy(e.Hash[:], b[:20])
		flag := b[20]
		b = b[21:]
		if flag == 1 {
			v, n := binary.Varint(b)
			if n <= 0 {
				return errors.New("rowid hỏng")
			}
			e.Rowid, e.HasID = v, true
			b = b[n:]
		}
		t.Entries[key] = e
	}
	return nil
}

func compress(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	w, err := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(b); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decompress(b []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}
