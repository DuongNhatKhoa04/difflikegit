-- =============================================================================
--  BỘ QUERY HỖ TRỢ KỸ THUẬT — DB POS tiệm nail (Nail_Data.db)
--  Đọc support/README.md trước khi dùng.
--
--  Quy ước:
--    * Index tạm luôn đặt tên  zz_support_...  và được XOÁ ở bước cuối mỗi mục
--      → DB trở lại đúng cấu trúc ban đầu.
--    * Tham số (ngày, SĐT, số bill...) nằm ở dòng  WITH p AS (SELECT ...)  đầu mỗi
--      câu — chỉ cần sửa ở đó.
--    * Ngày trong DB dạng  MM/DD/YYYY  (vd 12/16/2026).
--    * Tiền trong Card_Receipt / Batch tính bằng CENT (6150 = $61.50).
--    * Mục có [SỬA DỮ LIỆU] mới thay đổi DB; các mục khác chỉ đọc.
--
--  Cách chạy trong DB Browser for SQLite (tab Execute SQL):
--    bôi đen TỪNG BƯỚC [1] [2] [3]... rồi bấm Ctrl+Return (chạy phần được chọn).
--    - Mục chỉ đọc: xem xong bấm "Revert Changes" → index tạm tự biến mất.
--    - Mục sửa dữ liệu: chạy hết các bước (kể cả bước xoá index) rồi "Write Changes".
--    KHÔNG gõ BEGIN / COMMIT trong DB Browser (nó tự mở transaction).
-- =============================================================================


-- #############################################################################
-- 0. KIỂM TRA TRƯỚC / SAU KHI LÀM
-- #############################################################################

-- [0.1] Toàn vẹn file DB (phải ra 1 dòng "ok")
PRAGMA integrity_check;

-- [0.2] Còn sót index tạm không? (phải ra 0 dòng). Nếu có: copy cột "lenh" ra chạy.
SELECT name, 'DROP INDEX IF EXISTS "' || name || '";' AS lenh
FROM sqlite_master WHERE type = 'index' AND name LIKE 'zz_support_%';

-- [0.3] Ngày làm việc hiện tại của app + số dòng các bảng chính
SELECT 'System.Working_Day' AS muc, (SELECT Working_Day FROM System LIMIT 1) AS gia_tri
UNION ALL SELECT 'Customer',         (SELECT count(*) FROM Customer)
UNION ALL SELECT 'Bill',             (SELECT count(*) FROM Bill)
UNION ALL SELECT 'Turn',             (SELECT count(*) FROM Turn)
UNION ALL SELECT 'Card_Receipt',     (SELECT count(*) FROM Card_Receipt)
UNION ALL SELECT 'Request_Service',  (SELECT count(*) FROM Request_Service)
UNION ALL SELECT 'Appointment',      (SELECT count(*) FROM Appointment)
UNION ALL SELECT 'Promotion',        (SELECT count(*) FROM Promotion)
UNION ALL SELECT 'Promotion_Redeem', (SELECT count(*) FROM Promotion_Redeem)
UNION ALL SELECT 'InOut',            (SELECT count(*) FROM InOut)
UNION ALL SELECT 'Action',           (SELECT count(*) FROM Action);


-- #############################################################################
-- 1. LỖI "Check System DateTime" (system date ... before workingday ...)
--    App chặn khi giờ máy NHỎ HƠN thời gian của dữ liệu đã ghi (nghi chỉnh giờ lùi).
--    Query dùng giờ của máy đang chạy DB Browser → nên chạy ngay trên máy POS.
-- #############################################################################

-- [1.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_inout_date   ON InOut(date);
CREATE INDEX IF NOT EXISTS zz_support_turn_date    ON Turn(Date);
CREATE INDEX IF NOT EXISTS zz_support_bill_realday ON Bill(realday);
CREATE INDEX IF NOT EXISTS zz_support_action_wday  ON Action(workingday);

-- [1.2] Dữ liệu HÔM NAY có giờ TRỄ HƠN giờ máy hiện tại (= thủ phạm)
WITH p AS (SELECT strftime('%m/%d/%Y', 'now', 'localtime') AS today,
                  CAST(strftime('%H', 'now', 'localtime') AS INT) * 60
                + CAST(strftime('%M', 'now', 'localtime') AS INT) AS now_min),
rec AS (
  SELECT 'InOut vào'  AS bang, id AS dong, inhour      AS gio FROM InOut, p WHERE date = p.today
  UNION ALL SELECT 'InOut ra',  id, outhour     FROM InOut, p WHERE date = p.today AND outhour IS NOT NULL
  UNION ALL SELECT 'Turn vào',  Id, workinghour FROM Turn,  p WHERE Date = p.today
  UNION ALL SELECT 'Turn xong', Id, donehour    FROM Turn,  p WHERE Date = p.today
  UNION ALL SELECT 'Turn trả',  Id, payhour     FROM Turn,  p WHERE Date = p.today
  UNION ALL SELECT 'Bill',      table_id, Hour  FROM Bill,  p WHERE realday = p.today
  UNION ALL SELECT 'Action',    id, substr(date, 12) FROM Action, p WHERE workingday = p.today
  UNION ALL SELECT 'Account_Temp', Id, Hour     FROM Account_Temp, p WHERE Date = p.today
),
m AS (  -- đổi "11:47 AM" hoặc "14:23" thành số phút trong ngày
  SELECT *, (CAST(substr(gio, 1, instr(gio, ':') - 1) AS INT)
             % CASE WHEN gio LIKE '%M' THEN 12 ELSE 24 END
             + CASE WHEN gio LIKE '%PM' THEN 12 ELSE 0 END) * 60
           + CAST(substr(gio, instr(gio, ':') + 1, 2) AS INT) AS phut
  FROM rec WHERE gio IS NOT NULL AND gio <> ''
)
SELECT bang, dong, gio, (SELECT today FROM p) AS hom_nay,
       printf('%02d:%02d', (SELECT now_min FROM p) / 60, (SELECT now_min FROM p) % 60) AS gio_may
FROM m WHERE phut > (SELECT now_min FROM p)
ORDER BY phut DESC;

-- [1.3] Dữ liệu có NGÀY SAU hôm nay (lịch hẹn tương lai là bình thường nên không tính)
WITH p AS (SELECT strftime('%Y%m%d', 'now', 'localtime') AS today_iso),
rec AS (
  SELECT 'System.Working_Day' AS bang, Id AS dong, Working_Day AS ngay FROM System
  UNION ALL SELECT 'InOut',  id,       date        FROM InOut
  UNION ALL SELECT 'Turn',   Id,       Date        FROM Turn
  UNION ALL SELECT 'Bill',   table_id, realday     FROM Bill
  UNION ALL SELECT 'Action', id,       workingday  FROM Action
  UNION ALL SELECT 'Card_Receipt', countid, date   FROM Card_Receipt
)
SELECT bang, dong, ngay FROM rec, p
WHERE substr(ngay, 7, 4) || substr(ngay, 1, 2) || substr(ngay, 4, 2) > p.today_iso
ORDER BY ngay DESC;

-- [1.4] Dọn index
DROP INDEX IF EXISTS zz_support_inout_date;
DROP INDEX IF EXISTS zz_support_turn_date;
DROP INDEX IF EXISTS zz_support_bill_realday;
DROP INDEX IF EXISTS zz_support_action_wday;


-- #############################################################################
-- 2. TRA CỨU KHÁCH HÀNG theo SĐT / tên: điểm, số lần đến, lần cuối, lịch hẹn
-- #############################################################################

-- [2.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_rs_phone    ON Request_Service(phone);
CREATE INDEX IF NOT EXISTS zz_support_appt_phone  ON Appointment(Phone);
CREATE INDEX IF NOT EXISTS zz_support_cust_phone  ON Customer(phone);

-- [2.2] Xem (sửa SĐT hoặc tên; để '' nếu không dùng)
WITH p AS (SELECT '2295062301' AS sdt, '' AS ten)
SELECT c.id, c.name, c.phone, c.birthday,
       pr.code  AS ma_tich_diem,
       pr.point AS diem_hien_tai,
       (SELECT count(*)   FROM Request_Service r WHERE r.phone = c.phone) AS so_lan_checkin,
       (SELECT max(substr(ddate,7,4)||'-'||substr(ddate,1,2)||'-'||substr(ddate,4,2))
          FROM Request_Service r WHERE r.phone = c.phone) AS lan_cuoi,
       (SELECT count(*)   FROM Appointment a WHERE a.Phone = c.phone) AS so_lich_hen
FROM Customer c, p
LEFT JOIN Promotion pr ON pr.phone = c.phone
WHERE (p.sdt <> '' AND c.phone = p.sdt)
   OR (p.ten <> '' AND c.name LIKE '%' || p.ten || '%');

-- [2.3] Dọn index
DROP INDEX IF EXISTS zz_support_rs_phone;
DROP INDEX IF EXISTS zz_support_appt_phone;
DROP INDEX IF EXISTS zz_support_cust_phone;


-- #############################################################################
-- 3. [SỬA DỮ LIỆU] XOÁ KHÁCH 0 LẦN ĐẾN TIỆM
--    "0 lần" = không có check-in (Request_Service), không có lịch hẹn, không có điểm.
--    Lưu ý: Request_Service có thể đã bị app xoá bớt dữ liệu cũ → kiểm tra [3.2] trước.
-- #############################################################################

-- [3.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_rs_phone   ON Request_Service(phone);
CREATE INDEX IF NOT EXISTS zz_support_appt_phone ON Appointment(Phone);

-- [3.2] Lịch sử check-in còn lưu từ ngày nào (khách chỉ đến trước ngày này sẽ bị coi là 0 lần)
SELECT min(substr(ddate,7,4)||'-'||substr(ddate,1,2)||'-'||substr(ddate,4,2)) AS checkin_som_nhat,
       count(*) AS so_luot FROM Request_Service;

-- [3.3] Xem trước danh sách sẽ xoá
SELECT c.id, c.name, c.phone
FROM Customer c
WHERE NOT EXISTS (SELECT 1 FROM Request_Service r WHERE r.phone = c.phone)
  AND NOT EXISTS (SELECT 1 FROM Appointment a     WHERE a.Phone = c.phone)
  AND NOT EXISTS (SELECT 1 FROM Promotion p       WHERE p.phone = c.phone AND p.point > 0);

-- [3.4] Xoá (số dòng bị xoá phải khớp số dòng ở [3.3])
DELETE FROM Customer
WHERE NOT EXISTS (SELECT 1 FROM Request_Service r WHERE r.phone = Customer.phone)
  AND NOT EXISTS (SELECT 1 FROM Appointment a     WHERE a.Phone = Customer.phone)
  AND NOT EXISTS (SELECT 1 FROM Promotion p       WHERE p.phone = Customer.phone AND p.point > 0);

-- [3.5] Dọn index → rồi bấm Write Changes
DROP INDEX IF EXISTS zz_support_rs_phone;
DROP INDEX IF EXISTS zz_support_appt_phone;


-- #############################################################################
-- 4. [SỬA DỮ LIỆU] KHÁCH TRÙNG SỐ ĐIỆN THOẠI — giữ bản id nhỏ nhất (tạo sớm nhất)
-- #############################################################################

-- [4.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_cust_phone ON Customer(phone);

-- [4.2] Xem các SĐT bị trùng
SELECT phone, count(*) AS so_ban, group_concat(id || ':' || name, ' | ') AS cac_ban
FROM Customer GROUP BY phone HAVING count(*) > 1 ORDER BY so_ban DESC;

-- [4.3] Xoá bản trùng (giữ id nhỏ nhất của mỗi SĐT)
DELETE FROM Customer
WHERE id NOT IN (SELECT min(id) FROM Customer GROUP BY phone);

-- [4.4] Dọn index → rồi bấm Write Changes
DROP INDEX IF EXISTS zz_support_cust_phone;


-- #############################################################################
-- 5. KHÁCH LÂU KHÔNG QUAY LẠI (để gửi tin nhắn / khuyến mãi) — chỉ đọc
-- #############################################################################

-- [5.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_rs_phone ON Request_Service(phone);

-- [5.2] Khách có lần đến cuối cách hôm nay hơn N ngày
WITH p AS (SELECT 60 AS so_ngay),
last AS (
  SELECT phone, max(substr(ddate,7,4)||'-'||substr(ddate,1,2)||'-'||substr(ddate,4,2)) AS lan_cuoi,
         count(*) AS so_lan
  FROM Request_Service WHERE phone <> '' GROUP BY phone
)
SELECT c.id, c.name, c.phone, l.lan_cuoi, l.so_lan,
       CAST(julianday('now', 'localtime') - julianday(l.lan_cuoi) AS INT) AS so_ngay_vang
FROM last l JOIN Customer c ON c.phone = l.phone, p
WHERE julianday('now', 'localtime') - julianday(l.lan_cuoi) > p.so_ngay
ORDER BY l.lan_cuoi;

-- [5.3] Dọn index
DROP INDEX IF EXISTS zz_support_rs_phone;


-- #############################################################################
-- 6. ĐIỂM THƯỞNG (LOYALTY) theo SĐT: điểm hiện tại + lịch sử cộng/trừ
--    Promotion.code là mã tích điểm của khách; Promotion_Redeem ghi từng lần cộng/trừ.
-- #############################################################################

-- [6.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_pr_code ON Promotion_Redeem(code);

-- [6.2] Xem
WITH p AS (SELECT '2295062301' AS sdt)
SELECT pr.code, pr.phone, pr.point AS diem_hien_tai,
       h.workingdate AS ngay, h.hour AS gio, h.point AS diem, h.type AS loai, h.bill_id AS so_bill
FROM Promotion pr, p
LEFT JOIN Promotion_Redeem h ON h.code = pr.code
WHERE pr.phone = p.sdt
ORDER BY h.id DESC;

-- [6.3] Dọn index
DROP INDEX IF EXISTS zz_support_pr_code;


-- #############################################################################
-- 7. GIFT CARD theo số thẻ: bán ngày nào, đã dùng bao nhiêu, còn lại bao nhiêu
-- #############################################################################

-- [7.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_redeem_num ON Redeem(Num);

-- [7.2] Tóm tắt thẻ
WITH p AS (SELECT '888889394' AS so_the)
SELECT g.Num AS so_the, g.Price AS gia_tri_ban, g.Date AS ngay_ban, g.Hour AS gio_ban,
       json_extract(g.option, '$.staff') AS nguoi_ban,
       IFNULL((SELECT sum(r.Price) FROM Redeem r WHERE r.Num = g.Num), 0) AS da_dung,
       g.Price - IFNULL((SELECT sum(r.Price) FROM Redeem r WHERE r.Num = g.Num), 0) AS con_lai
FROM Gift g, p WHERE g.Num = p.so_the;

-- [7.3] Các lần dùng thẻ
WITH p AS (SELECT '888889394' AS so_the)
SELECT r.Id, r.WorkingDate AS ngay, r.Hour AS gio, r.Price AS so_tien, r.Type AS loai, r.bill_id AS so_bill
FROM Redeem r, p WHERE r.Num = p.so_the ORDER BY r.Id;

-- [7.4] Dọn index
DROP INDEX IF EXISTS zz_support_redeem_num;


-- #############################################################################
-- 8. BILL & DOANH THU TRONG NGÀY
--    Số bill (Bill.Id) đánh lại từ 1 mỗi ngày → luôn đi kèm ngày (Bill.realday).
-- #############################################################################

-- [8.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_bill_realday ON Bill(realday);
CREATE INDEX IF NOT EXISTS zz_support_turn_bill    ON Turn(Bill_Id, Date);
CREATE INDEX IF NOT EXISTS zz_support_card_bill    ON Card_Receipt(bill_id, date);
CREATE INDEX IF NOT EXISTS zz_support_pr_bill      ON Promotion_Redeem(bill_id, workingdate);

-- [8.2] Danh sách bill trong ngày
WITH p AS (SELECT '11/30/2026' AS ngay)
SELECT b.Id AS so_bill, b.Hour AS gio, b.Service AS dich_vu, b.Tip AS tip, b.Discount AS giam_gia,
       b.Cash AS tien_mat, b.Card AS the, b.Gift AS gift, b.Other AS khac, b.surcharge AS phu_phi,
       (SELECT count(*) FROM Turn t WHERE t.Bill_Id = b.Id AND t.Date = b.realday) AS so_turn,
       b.table_id
FROM Bill b, p WHERE b.realday = p.ngay ORDER BY b.Id;

-- [8.3] Tổng trong ngày, đặt cạnh số đã chốt sổ (Shop_Total) để đối chiếu
WITH p AS (SELECT '11/30/2026' AS ngay)
SELECT 'Tổng các bill' AS nguon, count(*) AS so_bill, round(sum(Service),2) AS dich_vu, round(sum(Tip),2) AS tip,
       round(sum(Cash),2) AS tien_mat, round(sum(Card),2) AS the, round(sum(Discount),2) AS giam_gia
FROM Bill, p WHERE realday = p.ngay
UNION ALL
SELECT 'Shop_Total (chốt sổ)', NULL, round(Service,2), round(Tip,2), round(Cash,2), round(Card,2), round(Discount,2)
FROM Shop_Total, p WHERE Date = p.ngay;

-- [8.4] Chi tiết MỘT bill: dịch vụ/thợ, giao dịch thẻ, điểm thưởng
WITH p AS (SELECT '11/30/2026' AS ngay, 9 AS so_bill)
SELECT 'Turn' AS loai, t.Id AS ma, a.FirstName AS tho, t.Price AS so_tien, t.Tip AS tip,
       t.workinghour || ' → ' || IFNULL(t.payhour, '') AS gio,
       json_extract(t.Name, '$[0].name') AS dich_vu
FROM Turn t JOIN p ON t.Bill_Id = p.so_bill AND t.Date = p.ngay
LEFT JOIN Account a ON a.Id = t.Account_Id
UNION ALL
SELECT 'Thẻ ****' || c.last4, c.id, NULL, c.amount / 100.0, c.tip / 100.0, c.hour, NULL
FROM Card_Receipt c JOIN p ON c.bill_id = p.so_bill AND c.date = p.ngay
UNION ALL
SELECT 'Điểm', h.code, NULL, h.point, NULL, h.hour, NULL
FROM Promotion_Redeem h JOIN p ON h.bill_id = p.so_bill AND h.workingdate = p.ngay;

-- [8.5] Bill có trả thẻ nhưng KHÔNG có giao dịch thẻ (Card_Receipt) trong ngày
WITH p AS (SELECT '11/30/2026' AS ngay)
SELECT b.Id AS so_bill, b.Hour, b.Card
FROM Bill b, p
WHERE b.realday = p.ngay AND b.Card > 0
  AND NOT EXISTS (SELECT 1 FROM Card_Receipt c WHERE c.bill_id = b.Id AND c.date = b.realday);

-- [8.6] Giao dịch thẻ KHÔNG thuộc bill nào trong ngày
WITH p AS (SELECT '11/30/2026' AS ngay)
SELECT c.countid, c.id, c.bill_id, c.hour, c.amount / 100.0 AS so_tien, c.last4
FROM Card_Receipt c, p
WHERE c.date = p.ngay
  AND NOT EXISTS (SELECT 1 FROM Bill b WHERE b.Id = c.bill_id AND b.realday = c.date);

-- [8.7] Dọn index
DROP INDEX IF EXISTS zz_support_bill_realday;
DROP INDEX IF EXISTS zz_support_turn_bill;
DROP INDEX IF EXISTS zz_support_card_bill;
DROP INDEX IF EXISTS zz_support_pr_bill;


-- #############################################################################
-- 9. ĐỐI CHIẾU THẺ: tổng Card_Receipt vs Batch (chốt máy thẻ) theo ngày
-- #############################################################################

-- [9.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_card_date ON Card_Receipt(date);

-- [9.2] Xem 14 ngày gần nhất (đơn vị $; tổng thẻ = tiền + tip, phải bằng Batch)
WITH c AS (
  SELECT date AS ngay, count(*) AS so_gd, sum(amount + tip) / 100.0 AS tong_the, sum(tip) / 100.0 AS tip_the
  FROM Card_Receipt GROUP BY date
), b AS (
  SELECT workingday AS ngay, sum(total) / 100.0 AS tong_batch, count(*) AS so_batch
  FROM Batch GROUP BY workingday
)
SELECT c.ngay, c.so_gd, c.tong_the, c.tip_the, b.tong_batch,
       CASE WHEN b.ngay IS NULL THEN 'chưa chốt batch' ELSE round(b.tong_batch - c.tong_the, 2) END AS chenh_lech
FROM c LEFT JOIN b ON b.ngay = c.ngay
ORDER BY substr(c.ngay,7,4)||substr(c.ngay,1,2)||substr(c.ngay,4,2) DESC
LIMIT 14;

-- [9.3] Dọn index
DROP INDEX IF EXISTS zz_support_card_date;


-- #############################################################################
-- 10. NHÂN VIÊN: turn & doanh thu theo thợ, chấm công
-- #############################################################################

-- [10.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_turn_date  ON Turn(Date);
CREATE INDEX IF NOT EXISTS zz_support_inout_date ON InOut(date);

-- [10.2] Doanh thu từng thợ trong khoảng ngày
WITH p AS (SELECT '11/01/2026' AS tu_ngay, '11/30/2026' AS den_ngay),
k AS (SELECT substr(tu_ngay,7,4)||substr(tu_ngay,1,2)||substr(tu_ngay,4,2) AS a,
             substr(den_ngay,7,4)||substr(den_ngay,1,2)||substr(den_ngay,4,2) AS b FROM p)
SELECT a.Id, a.FirstName AS tho, count(*) AS so_turn,
       round(sum(t.Price),2) AS doanh_thu, round(sum(t.Tip),2) AS tip, round(sum(t.Discount),2) AS giam_gia
FROM Turn t JOIN Account a ON a.Id = t.Account_Id, k
WHERE substr(t.Date,7,4)||substr(t.Date,1,2)||substr(t.Date,4,2) BETWEEN k.a AND k.b
GROUP BY a.Id ORDER BY doanh_thu DESC;

-- [10.3] Chấm công trong ngày
WITH p AS (SELECT '11/30/2026' AS ngay)
SELECT io.id, a.FirstName AS tho, io.inhour AS vao, io.outhour AS ra, json_extract(io.option, '$.admin') AS vai_tro
FROM InOut io LEFT JOIN Account a ON a.Id = io.account_id, p
WHERE io.date = p.ngay ORDER BY io.inhour;

-- [10.4] Quên check-out (các ngày trước hôm nay, chưa có giờ ra)
--        Nếu tiệm không dùng check-out thì mục này luôn ra nhiều dòng — bỏ qua.
SELECT io.id, io.date, a.FirstName AS tho, io.inhour
FROM InOut io LEFT JOIN Account a ON a.Id = io.account_id
WHERE (io.outhour IS NULL OR io.outhour = '')
  AND io.date <> strftime('%m/%d/%Y', 'now', 'localtime')
ORDER BY substr(io.date,7,4)||substr(io.date,1,2)||substr(io.date,4,2) DESC
LIMIT 100;

-- [10.5] Dọn index
DROP INDEX IF EXISTS zz_support_turn_date;
DROP INDEX IF EXISTS zz_support_inout_date;


-- #############################################################################
-- 11. LỊCH HẸN theo ngày / theo SĐT
-- #############################################################################

-- [11.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_appt_date  ON Appointment(Date);
CREATE INDEX IF NOT EXISTS zz_support_appt_phone ON Appointment(Phone);

-- [11.2] Lịch hẹn của một ngày
WITH p AS (SELECT '12/14/2026' AS ngay)
SELECT ap.Id, ap.Hour AS gio, ap.Name AS khach, ap.Phone, a.FirstName AS tho,
       json_extract(ap.service, '$[0].name') AS dich_vu, json_extract(ap.More, '$.note') AS ghi_chu
FROM Appointment ap LEFT JOIN Account a ON a.Id = ap.Account_Id, p
WHERE ap.Date = p.ngay ORDER BY ap.Hour;

-- [11.3] Lịch hẹn của một khách
WITH p AS (SELECT '9124649698' AS sdt)
SELECT Id, Date, Hour, Name, json_extract(service, '$[0].name') AS dich_vu
FROM Appointment, p WHERE Phone = p.sdt
ORDER BY substr(Date,7,4)||substr(Date,1,2)||substr(Date,4,2) DESC;

-- [11.4] Dọn index
DROP INDEX IF EXISTS zz_support_appt_date;
DROP INDEX IF EXISTS zz_support_appt_phone;


-- #############################################################################
-- 12. LIÊN KẾT BỊ HỎNG (dữ liệu mồ côi) — chỉ đọc
-- #############################################################################

-- [12.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_bill_id_day ON Bill(Id, realday);

-- [12.2] Turn đã thanh toán (Bill_Id > 0) nhưng không tìm thấy bill
SELECT t.Id, t.Date, t.Bill_Id, t.Price, t.Account_Id
FROM Turn t
WHERE t.Bill_Id > 0
  AND NOT EXISTS (SELECT 1 FROM Bill b WHERE b.Id = t.Bill_Id AND b.realday = t.Date)
ORDER BY t.Id DESC LIMIT 200;

-- [12.3] Turn trỏ tới thợ không còn trong danh sách
SELECT t.Id, t.Date, t.Account_Id FROM Turn t
WHERE NOT EXISTS (SELECT 1 FROM Account a WHERE a.Id = t.Account_Id)
ORDER BY t.Id DESC LIMIT 200;

-- [12.4] Dọn index
DROP INDEX IF EXISTS zz_support_bill_id_day;


-- #############################################################################
-- 13. CUỐI BUỔI: kiểm tra lại
--    Chạy lại [0.1] (phải "ok") và [0.2] (phải 0 dòng).
--    KHÔNG chạy VACUUM: với các bảng không có INTEGER PRIMARY KEY (Service, Info,
--    Account_Image...) SQLite có thể đánh lại rowid, app có thể đọc sai.
-- #############################################################################


-- #############################################################################
-- 14. KHÁCH CÓ ĐIỂM > 0 NHƯNG SỐ LẦN ĐẾN = 0 — chỉ đọc
--     "Lần đến" tính theo 2 nguồn, hiện cả hai:
--       so_lan_checkin   = số dòng check-in trong Request_Service (theo SĐT)
--       so_lan_tich_diem = số lần được CỘNG điểm (Promotion_Redeem.type = 0, theo mã)
--     Mặc định lọc khách = 0 ở CẢ HAI. Muốn lọc theo 1 nguồn thì xoá dòng còn lại
--     trong phần WHERE cuối câu.
--     Nguyên nhân thường gặp: điểm được nhập tay / chuyển từ hệ thống cũ, hoặc lịch
--     sử check-in cũ đã bị app xoá (xem [3.2]).
-- #############################################################################

-- [14.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_rs_phone ON Request_Service(phone);
CREATE INDEX IF NOT EXISTS zz_support_pr_code  ON Promotion_Redeem(code);

-- [14.2] Xem
WITH k AS (
  SELECT pr.code, pr.phone, pr.point, pr.date AS ngay_tao_ma,
         (SELECT count(*) FROM Request_Service r  WHERE r.phone = pr.phone)            AS so_lan_checkin,
         (SELECT count(*) FROM Promotion_Redeem h WHERE h.code = pr.code AND h.type = 0) AS so_lan_tich_diem,
         (SELECT count(*) FROM Promotion_Redeem h WHERE h.code = pr.code AND h.type = 1) AS so_lan_dung_diem
  FROM Promotion pr
  WHERE pr.point > 0
)
SELECT c.id, c.name, k.phone, k.code AS ma_tich_diem, k.point AS diem, k.ngay_tao_ma,
       k.so_lan_checkin, k.so_lan_tich_diem, k.so_lan_dung_diem
FROM k LEFT JOIN Customer c ON c.phone = k.phone
WHERE k.so_lan_checkin = 0
  AND k.so_lan_tich_diem = 0
ORDER BY k.point DESC;

-- [14.3] Dọn index
DROP INDEX IF EXISTS zz_support_rs_phone;
DROP INDEX IF EXISTS zz_support_pr_code;


-- #############################################################################
-- 15. KHỚP MÀN HÌNH KHÁCH HÀNG CỦA POS (cột Points / Visits / Last Visit) — chỉ đọc
--     POS tính "Visits" = số dòng lịch sử điểm (Promotion_Redeem) của MÃ tích điểm hiện tại,
--     KHÔNG phải số lần check-in. Nếu tiệm từng nhập/đổi mã hàng loạt (vd. chuyển hệ thống),
--     lịch sử trước đó nằm ở mã cũ → khách đã đến nhiều lần vẫn hiện "0 visit".
--     Cột phan_loai giúp quyết định: CHỈ khách "không có dấu vết" mới nên cân nhắc xoá.
-- #############################################################################

-- [15.1] Tạo index
CREATE INDEX IF NOT EXISTS zz_support_pr_code    ON Promotion_Redeem(code);
CREATE INDEX IF NOT EXISTS zz_support_rs_phone   ON Request_Service(phone);
CREATE INDEX IF NOT EXISTS zz_support_appt_phone ON Appointment(Phone);

-- [15.2] Ngày tạo mã tích điểm: nếu một ngày có hàng nghìn mã → đã nhập/đổi mã hàng loạt
SELECT date AS ngay_tao_ma, count(*) AS so_ma FROM Promotion GROUP BY date ORDER BY so_ma DESC LIMIT 5;

-- [15.3] Danh sách giống POS (Visit 0 - 0, Min Point 0) + phân loại
WITH p AS (SELECT 0 AS min_point),
k AS (
  SELECT c.id, c.name, c.phone, pr.point, pr.date AS ngay_tao_ma,
         (SELECT count(*) FROM Request_Service r WHERE r.phone = c.phone) AS so_lan_checkin,
         (SELECT max(substr(ddate,7,4)||'-'||substr(ddate,1,2)||'-'||substr(ddate,4,2))
            FROM Request_Service r WHERE r.phone = c.phone)              AS checkin_cuoi,
         (SELECT count(*) FROM Appointment a WHERE a.Phone = c.phone)     AS so_lich_hen
  FROM Customer c
  JOIN Promotion pr ON pr.phone = c.phone, p
  WHERE pr.point >= p.min_point
    AND NOT EXISTS (SELECT 1 FROM Promotion_Redeem h WHERE h.code = pr.code)
)
SELECT *, CASE
    WHEN so_lan_checkin > 0 THEN 'Đã đến (có check-in) — GIỮ'
    WHEN so_lich_hen    > 0 THEN 'Có lịch hẹn — GIỮ'
    WHEN point          > 0 THEN 'Chỉ có điểm (nhập từ hệ thống cũ?) — hỏi tiệm'
    ELSE 'Không có dấu vết — có thể xoá' END AS phan_loai
FROM k ORDER BY name;

-- [15.4] Dọn index
DROP INDEX IF EXISTS zz_support_pr_code;
DROP INDEX IF EXISTS zz_support_rs_phone;
DROP INDEX IF EXISTS zz_support_appt_phone;


-- #############################################################################
-- 16. KHÁCH KHÔNG ĐẾN TRONG 1 NĂM (không check-in, không lịch hẹn, không còn điểm) — chỉ đọc
--     Đổi khoảng thời gian ở dòng WITH p: '-1 year', '-6 months', '-2 years'...
--     Muốn tính cả khách còn điểm: xoá dòng điều kiện Promotion.
-- #############################################################################

-- [16.1] Tạo index (SĐT + ngày → tra cứu trong index, không đọc bảng)
CREATE INDEX IF NOT EXISTS zz_support_rs_phone_date   ON Request_Service(phone, ddate);
CREATE INDEX IF NOT EXISTS zz_support_appt_phone_date ON Appointment(Phone, Date);

-- [16.2] Khách KHÔNG check-in và KHÔNG có lịch hẹn trong 1 năm gần nhất (kể cả lịch hẹn tương lai)
WITH p AS (SELECT date('now', 'localtime', '-1 year') AS tu_ngay)   -- đổi '-1 year' thành '-6 months', '-2 years'...
SELECT c.id, c.name, c.phone,
       (SELECT max(substr(r.ddate,7,4)||'-'||substr(r.ddate,1,2)||'-'||substr(r.ddate,4,2))
          FROM Request_Service r WHERE r.phone = c.phone)                   AS checkin_cuoi,
       (SELECT point FROM Promotion pr WHERE pr.phone = c.phone)            AS diem
FROM Customer c, p
WHERE NOT EXISTS (SELECT 1 FROM Request_Service r WHERE r.phone = c.phone
                    AND substr(r.ddate,7,4)||'-'||substr(r.ddate,1,2)||'-'||substr(r.ddate,4,2) >= p.tu_ngay)
  AND NOT EXISTS (SELECT 1 FROM Appointment a WHERE a.Phone = c.phone
                    AND substr(a.Date,7,4)||'-'||substr(a.Date,1,2)||'-'||substr(a.Date,4,2) >= p.tu_ngay)
  AND NOT EXISTS (SELECT 1 FROM Promotion pr WHERE pr.phone = c.phone AND pr.point > 0)
ORDER BY checkin_cuoi;

-- [16.3] Dọn index
DROP INDEX IF EXISTS zz_support_rs_phone_date;
DROP INDEX IF EXISTS zz_support_appt_phone_date;
