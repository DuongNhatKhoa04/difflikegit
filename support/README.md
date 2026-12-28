# Bộ query hỗ trợ kỹ thuật — DB POS tiệm nail

File query: [`queries.sql`](queries.sql). Mọi câu đã chạy thử trên DB mẫu (`Nail_Data.db`):
0 lỗi, và sau khi chạy hết, cấu trúc DB **giống hệt ban đầu** (không sót index).

## Nguyên tắc an toàn (luôn làm)

1. **Đóng phần mềm POS** (và máy check-in) trước khi mở DB.
2. **Sao lưu**: copy file `.db` ra chỗ khác (hoặc dùng dbgit, tự sao lưu khi áp dụng).
3. Chạy `[0.1] PRAGMA integrity_check` → phải ra `ok`.
4. Làm việc → cuối buổi chạy `[0.2]` → phải ra **0 dòng** (không còn index tạm).
5. **Không chạy `VACUUM`**: SQLite có thể đánh lại rowid của các bảng không có khoá
   (`Service`, `Info`, `Account_Image`...), app có thể đọc sai.

## Vì sao phải tạo index rồi xoá index

Tiệm lâu năm có hàng trăm nghìn dòng `Request_Service`, `Turn`, `Card_Receipt`.
Các bảng này **không có index** trên cột hay tra cứu (SĐT, ngày, số bill), nên mỗi câu
tìm kiếm phải quét cả bảng cho từng dòng → treo. Ví dụ “xoá khách 0 lần”:
**1360 ms → 1 ms** sau khi có index (DB càng lớn càng chênh nhiều).

Index tạm luôn đặt tên `zz_support_...` và bị xoá ở bước cuối mỗi mục, nên DB trả về
đúng cấu trúc gốc của app. Nếu lỡ quên: chạy `[0.2]`, nó in sẵn lệnh `DROP INDEX` để chạy.

## Cách chạy trong DB Browser for SQLite

Tab **Execute SQL** → dán phần cần dùng → **bôi đen từng bước** `[1]`, `[2]`… → `Ctrl+Return`.

| Loại mục | Cách kết thúc |
|---|---|
| Chỉ đọc (tra cứu, đối chiếu) | Xem xong bấm **Revert Changes** → index tạm tự biến mất, file không đổi gì |
| **[SỬA DỮ LIỆU]** | Chạy hết các bước (kể cả bước `DROP INDEX`) → kiểm tra số dòng bị ảnh hưởng → **Write Changes** (`Ctrl+S`). Sai thì **Revert Changes** |

- **Không** gõ `BEGIN` / `COMMIT` trong DB Browser (báo lỗi *cannot start a transaction
  within a transaction* — DB Browser đã tự mở transaction; Write/Revert Changes chính là
  COMMIT/ROLLBACK).
- Tham số (ngày, SĐT, số bill…) nằm ở dòng `WITH p AS (SELECT ...)` đầu mỗi câu — chỉ sửa ở đó.

Dùng `sqlite3` dòng lệnh thì ngược lại: bọc phần sửa dữ liệu trong `BEGIN; … COMMIT;`
(sai thì `ROLLBACK;`).

## Danh sách mục

| # | Mục | Loại |
|---|---|---|
| 0 | Kiểm tra toàn vẹn, index sót, ngày làm việc, số dòng các bảng | đọc |
| 1 | Lỗi **“Check System DateTime”**: dữ liệu hôm nay có giờ trễ hơn giờ máy / dữ liệu có ngày tương lai | đọc |
| 2 | Tra cứu khách theo SĐT / tên: điểm, số lần đến, lần cuối, số lịch hẹn | đọc |
| 3 | Xoá khách 0 lần đến tiệm | **sửa** |
| 4 | Khách trùng SĐT — giữ bản tạo sớm nhất | **sửa** |
| 5 | Khách lâu không quay lại (> N ngày) | đọc |
| 6 | Điểm thưởng theo SĐT + lịch sử cộng/trừ | đọc |
| 7 | Gift card: bán ngày nào, đã dùng, còn lại | đọc |
| 8 | Bill trong ngày, tổng ngày vs chốt sổ (`Shop_Total`), chi tiết 1 bill, bill thẻ thiếu giao dịch, giao dịch thẻ không thuộc bill | đọc |
| 9 | Đối chiếu tổng thẻ với Batch (chốt máy thẻ) theo ngày | đọc |
| 10 | Doanh thu từng thợ theo khoảng ngày, chấm công, quên check-out | đọc |
| 11 | Lịch hẹn theo ngày / theo khách | đọc |
| 12 | Liên kết hỏng: Turn không có bill, Turn trỏ tới thợ không còn | đọc |
| 14 | Khách **có điểm > 0 nhưng số lần đến = 0** (theo check-in và theo số lần cộng điểm) | đọc |
| 15 | **Khớp màn hình Khách hàng của POS** (Visits = lịch sử điểm theo mã) + phân loại giữ/xoá | đọc |
| 16 | Khách **không đến trong 1 năm** (không check-in, không lịch hẹn, không còn điểm) — đổi được khoảng thời gian | đọc |

## Ghi nhớ về dữ liệu của app

| Điều cần biết | Chi tiết |
|---|---|
| Ngày | Chuỗi `MM/DD/YYYY` → so sánh ngày phải đổi sang `YYYYMMDD`: `substr(d,7,4)\|\|substr(d,1,2)\|\|substr(d,4,2)` |
| Giờ | Lẫn 2 kiểu: `11:47 AM` (Turn, Bill, Appointment) và `14:23` (InOut, Card_Receipt…) |
| Số bill | `Bill.Id` **đánh lại từ 1 mỗi ngày** → luôn đi kèm ngày (`Bill.realday`). Khoá thật là `table_id` |
| Nối bill | `Turn(Bill_Id, Date)`, `Card_Receipt(bill_id, date)`, `Promotion_Redeem(bill_id, workingdate)` → `Bill(Id, realday)` |
| Tiền thẻ | `Card_Receipt.amount`, `tip`, `Batch.total` tính bằng **cent**. Batch = amount + tip |
| Khách | Nối với lượt đến / lịch hẹn / điểm qua **số điện thoại** (`Request_Service.phone`, `Appointment.Phone`, `Promotion.phone`) |
| Trigger | Xoá `Employee_Total` → app tự xoá `Turn` theo `Total_Id`; xoá `Promotion_Redeem` → xoá `Feedback` |
| Lịch sử check-in | `Request_Service` có thể đã bị app xoá bớt dữ liệu cũ — xem `[3.2]` trước khi kết luận “khách 0 lần” |
| “Visits” trên POS | = số dòng `Promotion_Redeem` của **mã tích điểm hiện tại**, không phải số check-in. Tiệm từng nhập/đổi mã hàng loạt (xem `[15.2]`) thì lịch sử cũ nằm ở mã cũ → khách cũ hiện “0 visit” |

Sau mỗi lần sửa dữ liệu, nên dùng **dbgit** so sánh bản sao lưu (A) với DB vừa sửa (B) để
chắc chắn chỉ đúng bảng/dòng mong muốn bị thay đổi.
