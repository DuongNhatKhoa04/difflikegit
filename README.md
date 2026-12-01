# dbgit — quản lý phiên bản database SQLite giống git

`dbgit` theo dõi thay đổi của một file SQLite (vd. `Nail_Data.db` của phần mềm POS),
cho phép **xem khác biệt tới từng ô và từng key JSON**, lưu phiên bản (commit), tạo nhánh,
**merge nhiều phiên bản DB** và cho biết **thay đổi ảnh hưởng tới những bảng nào**.
Chạy hoàn toàn trên máy (local), một file thực thi duy nhất, có giao diện web tiếng Việt.

## Cài đặt / build

Cần Go 1.24+ (không cần CGO, không cần Node).

```bash
make build              # ./bin/dbgit
make windows            # ./bin/dbgit.exe (Windows 64-bit)
make test
```

## Dùng nhanh — So sánh & Merge (giao diện web)

Chạy `dbgit.exe` → trình duyệt mở `http://127.0.0.1:7788`:

1. Chọn **A** (file đích, sẽ được cập nhật) và **B** (file có thay đổi muốn lấy) → **So sánh**.
2. Tick những thay đổi muốn đưa từ B sang A: cả bảng (ô bên trái), từng dòng (cột ô tick trong lưới),
   hoặc bấm vào dòng để tick từng cột / từng trường JSON (vd. chỉ lấy nhóm dịch vụ `[name=Acrylic]`).
3. **Xem trước** (kèm cảnh báo liên kết giữa các bảng) → **Áp dụng vào A** (tự sao lưu A vào
   `.dbgit/backup` cạnh file A) hoặc **Lưu thành file mới**.

Không cần tạo repo. Các tính năng kiểu git bên dưới (commit, branch, lịch sử) vẫn có ở dòng lệnh
nhưng đã ẩn khỏi giao diện.

**Dòng lệnh:**

```bash
dbgit init Nail_Data.db --author Ryan   # tạo repo .dbgit cạnh file DB + commit đầu tiên
dbgit status --impact                  # thay đổi so với commit gần nhất + bảng bị ảnh hưởng
dbgit diff --table Bill --impact       # chi tiết từng dòng / ô / key JSON
dbgit commit -m "Chốt sổ 30/11"
dbgit log
dbgit branch may-2 HEAD~1 && dbgit checkout may-2
dbgit merge may-2                      # merge branch
dbgit merge D:\backup\Nail_Data_may2.db  # merge một file .db phiên bản khác
dbgit merge --status | --finish | --abort
dbgit compare a.db b.db --table Turn   # so 2 file bất kỳ, không cần repo
dbgit export HEAD~3 old.db             # xuất một phiên bản ra file
dbgit diff HEAD~1 HEAD --sql > patch.sql
dbgit relations                        # quan hệ giữa các bảng đã phát hiện
dbgit ui                               # giao diện web
```

Revision: `WORKING` (file hiện tại), `HEAD`, `HEAD~n`, tên branch, tag, mã commit, `file:<đường dẫn>`.

## Tính năng chính

| | |
|---|---|
| **Diff** | Theo khoá của từng bảng (PRIMARY KEY → UNIQUE NOT NULL → rowid cho bảng không khai báo khoá như `Service`, `Info` → theo nội dung cho bảng WITHOUT ROWID). Phân biệt INTEGER/REAL/TEXT/BLOB. Thay đổi cấu trúc bảng, index, trigger. |
| **JSON** | Ô JSON được trải phẳng thành từng trường và so như các cột: `tip: "1200" → "1500"`, `card["2"]: (không có) → "9.99"`. Phần tử mảng được ghép theo định danh (`id`, `name`, `num`…) nên đổi thứ tự hay sửa một phần tử hiện là **sửa trường** (`[name=Pedicure].price: 30 → 35`), không phải xoá rồi thêm. |
| **Merge 3 chiều** | Tìm tổ tiên chung → gộp tự động ở mức dòng, ô và **key JSON** (hai máy sửa 2 key khác nhau trong `Bill.Note` không bị conflict). Conflict: ô / xoá-vs-sửa / trùng khoá (2 máy cùng sinh id) / cấu trúc. Lựa chọn: Ours, Theirs, Base, giá trị tự nhập, “Gộp JSON ưu tiên Ours/Theirs”, “Giữ cả hai” (đánh lại id). |
| **Merge file .db** | Nhập file phiên bản khác thành branch `import/…`, tự đoán commit gốc chung bằng cách chấm điểm độ giống. |
| **Phân tích ảnh hưởng** | DB không khai báo FOREIGN KEY nên dbgit tự dò quan hệ: tên cột (`bill_id` → `Bill`) + đối chiếu dữ liệu thật, kể cả **khoá ghép với cột ngày** (`Turn(Bill_Id, WorkingDay) → Bill(Id, realday)` vì số bill đánh lại mỗi ngày) + đọc **trigger** (`delete_turn` xoá dây chuyền `Turn`). Mỗi thay đổi cho biết dòng nào ở bảng nào liên quan / mồ côi / bị xoá kèm. |
| **An toàn** | Mọi thao tác ghi đều sao lưu trước (`.dbgit/backup`, `VACUUM INTO`), dựng DB trong file tạm rồi thay thế nguyên tử, tạo trigger sau khi chèn dữ liệu, giữ rowid / `sqlite_sequence` / `user_version`, chạy `quick_check`, từ chối khi file đang bị POS giữ hoặc còn thay đổi chưa commit. |
| **Lưu trữ gọn** | Content-addressed: mỗi dòng chỉ lưu một lần (nén zlib) → DB mẫu 18 MB chỉ tốn ~12 MB cho commit đầu, các commit sau chỉ tốn phần thay đổi. |

## Kiến trúc (Clean Architecture)

```
cmd/dbgit/                  composition root: khởi tạo hạ tầng, tiêm vào usecase (DI)
internal/
  domain/                   thực thể + quy tắc nghiệp vụ thuần (không phụ thuộc gì bên ngoài)
    value.go, snapshot.go   Value/Row/TableMeta/Snapshot, mã hoá & hash nội dung
    keys.go                 KeyStrategy (Strategy + Chain of Responsibility) chọn khoá
    jsonx/                  cây JSON giữ thứ tự key, diff theo đường dẫn, merge 3 chiều
    diff/                   so sánh snapshot, xuất SQL patch
    merge/                  merge 3 chiều; resolver cho từng lựa chọn (Strategy)
    relation/               Inferrer (Strategy): FK / tên cột + dữ liệu / trigger; Analyzer ảnh hưởng
  usecase/                  nghiệp vụ ứng dụng + port (interface) cho hạ tầng
    ports.go                DatabaseGateway, SnapshotStore, CommitRepository, RefRepository… (Repository)
    app.go                  App — Facade cho tầng giao diện
    changes/history/branch/merge/misc.go   mỗi service một nhóm nghiệp vụ (SRP)
  infrastructure/           adapter hiện thực port (Adapter)
    sqlitedb/               đọc/ghi file SQLite người dùng, sao lưu
    store/                  kho .dbgit (repo.db, config.json, MERGE.json) — Abstract Factory
  interfaces/               tầng giao diện
    cli/                    Command pattern: mỗi lệnh là một Command trong Registry
    web/                    REST API JSON + UI tĩnh nhúng (embed), chỉ nghe 127.0.0.1
```

Phụ thuộc chỉ hướng vào trong: `interfaces → usecase → domain`, `infrastructure → usecase (port) → domain`.
Thêm nguồn dò quan hệ mới = thêm một `relation.Inferrer`; thêm lệnh CLI = thêm một `cli.Command`;
đổi nơi lưu trữ = hiện thực lại `usecase.Storage` — không phải sửa code nghiệp vụ (Open/Closed).

## Thư mục `.dbgit`

```
.dbgit/repo.db       object (dòng, cây bảng, snapshot), commit, branch/tag
.dbgit/config.json   cấu hình: khoá tự chỉnh, bảng/cột bỏ qua, quan hệ thủ công
.dbgit/MERGE.json    merge đang dở (tiếp tục được sau khi tắt máy)
.dbgit/backup/       bản sao file DB trước mỗi lần ghi (giữ 20 bản gần nhất)
```

> Lưu ý: hãy đóng phần mềm POS trước khi checkout / merge / khôi phục vì các thao tác này ghi lại file DB.
