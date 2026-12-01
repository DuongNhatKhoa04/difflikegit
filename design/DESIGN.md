# dbgit — Thiết kế (bản nháp để duyệt)

Công cụ kiểu git để theo dõi thay đổi của database SQLite (vd. `Nail_Data.db` của POS),
chạy hoàn toàn local. Viết bằng Go, ra **1 file thực thi duy nhất** (Windows/macOS/Linux),
gồm cả CLI và giao diện web local (`dbgit ui` → mở `http://localhost:7788`).

Mockup giao diện: [`ui-mockup.html`](ui-mockup.html) (mở bằng trình duyệt).

## 1. Các màn hình

| # | Màn hình | Chức năng |
|---|----------|-----------|
| 1 | **Changes** | So sánh DB hiện tại với commit HEAD: danh sách bảng đổi, lưới diff theo dòng/ô (thêm xanh, xoá đỏ, sửa vàng: giá trị cũ → mới), tab Schema / SQL patch, ô commit |
| 2 | **History** | Log commit kèm sơ đồ branch, lọc theo bảng/message; từ 1 commit: checkout, tạo branch, revert, tag, xuất .db, xuất SQL patch |
| 3 | **Commit detail** | Thống kê +/~/−, diff từng bảng, xem 1 dòng dạng record, gợi ý liên kết theo cột `*_id` |
| 4 | **Branches** | Tạo / checkout / xoá / merge branch, hiện ahead/behind |
| 5 | **Merge** | Merge 3 chiều theo từng ô: Base / Ours / Theirs / Kết quả; tự gộp phần không đụng nhau; xử lý conflict xoá-vs-sửa và trùng khoá (2 máy cùng sinh id) |
| 6 | **Compare 2 files** | So nhanh 2 file .db bất kỳ, không cần repo; import thành commit; xuất báo cáo HTML |
| 7 | **Browse** | Xem dữ liệu bảng tại commit/branch bất kỳ, “blame” xem dòng bị sửa ở commit nào |
| 8 | **Settings** | Chọn khoá so sánh cho từng bảng, bảng/cột bỏ qua, tuỳ chọn an toàn khi ghi |

## 2. CLI (tương đương)

```
dbgit init <file.db>            dbgit status            dbgit diff [a] [b] [--table T]
dbgit commit -m "msg"           dbgit log               dbgit show <commit>
dbgit branch [name]             dbgit checkout <ref>    dbgit merge <branch>
dbgit tag <name>                dbgit revert <commit>   dbgit export <ref> out.db|out.sql
dbgit compare a.db b.db         dbgit ui [--port 7788]
```

## 3. Lưu trữ (`.dbgit/` cạnh file DB)

- **Content-addressed** giống git: mỗi dòng được serialize chuẩn hoá → hash SHA-256 → lưu nén zstd.
  Dòng không đổi giữa các commit **không bị lưu lại** → 100 commit DB 18MB vẫn chỉ tốn vài MB.
- `table object` = schema + danh sách (key → row-hash) đã sắp xếp. `commit` = {parents, tree (bảng → table object), author, time, message}.
- Metadata (refs, index) lưu trong 1 file SQLite nội bộ `.dbgit/repo.db` cho nhanh và an toàn.
- Diff 2 commit = so 2 danh sách key→hash (chỉ dòng có hash khác mới cần đọc) → nhanh với bảng lớn.

## 4. Nhận diện dòng (rất quan trọng với DB mẫu)

Thứ tự ưu tiên chọn khoá cho mỗi bảng:
1. `PRIMARY KEY` (vd. `Bill` dùng `table_id`, **không phải** `Id`)
2. Cột `UNIQUE NOT NULL` đầu tiên (vd. `Account_Image.account_id`)
3. Không có khoá (`Info`, `Service`) → so theo nội dung cả dòng (multiset), chỉ ra được thêm/xoá, không có “sửa”.

Có thể ghi đè trong Settings. BLOB so bằng hash, hiện dạng `<blob 12KB sha:…>`.

## 5. Ghi vào DB (checkout / merge / revert) — an toàn trước tiên

- Luôn backup file .db trước khi ghi; từ chối nếu có thay đổi chưa commit (hoặc stash).
- Áp thay đổi trong **1 transaction**; tạm tắt trigger (DB mẫu có `delete_turn`, `delete_feedback`
  sẽ xoá dây chuyền), `PRAGMA foreign_keys=OFF` trong lúc áp, chạy `integrity_check` sau cùng.
- Giữ nguyên `sqlite_sequence` (AUTOINCREMENT) cho đúng với snapshot.
- Cảnh báo nếu file đang bị phần mềm POS mở/khoá.

## 6. Merge

- Tìm tổ tiên chung (merge-base) → so từng dòng theo khoá, từng ô theo cột.
- Chỉ 1 bên sửa ô → tự lấy. Cả 2 bên sửa cùng giá trị → tự lấy. Sửa khác nhau → **conflict**.
- Xoá vs sửa → conflict. Cả 2 bên thêm cùng khoá với nội dung khác → conflict trùng khoá,
  có nút “giữ cả hai” (đổi id bên kia + cảnh báo các bảng tham chiếu).
- Schema đổi khác nhau trên cùng bảng → conflict mức bảng.

## 7. Công nghệ

- Go 1.24, `modernc.org/sqlite` (pure Go, **không cần CGO** → build Windows dễ), `klauspost/compress/zstd`.
- UI: HTML/JS nhẹ (không cần Node khi build), nhúng vào binary bằng `embed`; server `net/http` chỉ nghe `127.0.0.1`.

## 8. Lộ trình đề xuất

1. Core: snapshot, commit, log, status, diff (CLI) + test với `Nail_Data.db`
2. UI: Changes, History, Commit detail, Compare 2 files
3. Branch, checkout, revert, export
4. Merge 3 chiều + màn hình giải quyết conflict
5. Đóng gói Windows `.exe`
