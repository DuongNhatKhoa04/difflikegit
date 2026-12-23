# Báo cáo dự án: dbgit & bộ query hỗ trợ dữ liệu POS

**Kết luận chung:** dự án đã tạo ra bộ công cụ giúp đội support **so sánh, merge có chọn lọc và xử lý dữ liệu POS một cách an toàn, nhanh và kiểm chứng được**, thay cho cách sửa DB thủ công dễ sai. Đề xuất đưa vào **chạy thử với đội support**, sau khi hoàn tất 3 việc: test trên Windows thật, ký số file chạy, và chuẩn hoá quy trình bảo mật dữ liệu.

---

## 1. Tình hình hiện tại

**Đội support đang xử lý dữ liệu POS của tiệm nail bằng tay. Cách này chậm, khó kiểm chứng và từng suýt gây mất dữ liệu khách.**

- **Không có công cụ so sánh hai phiên bản DB.** Khi tiệm cần gộp dữ liệu giữa các máy hoặc giữa các bản backup, support phải đối chiếu bằng mắt.
- **Dữ liệu khó đọc.** Hơn 20 cột lưu JSON (menu dịch vụ, ghi chú bill, giao dịch thẻ…). Một thay đổi nhỏ bên trong cũng hiện thành cả khối chữ dài.
- **DB không khai báo liên kết giữa các bảng**, nên không biết sửa hoặc xoá một dòng sẽ ảnh hưởng tới bảng nào. Ví dụ: số bill đánh lại từ 1 mỗi ngày, xoá `Employee_Total` thì trigger tự xoá `Turn` theo.
- **Query thủ công trên DB lớn bị treo.** Các bảng không có index (DB tiệm lớn tới 124 MB, gần 20.000 lượt check-in), và chưa có quy trình sao lưu hay xem trước.
- **Đã có rủi ro thật:** ở case Adorn Nails, tiệm yêu cầu xoá 998 khách "0 visit". Phân tích cho thấy **997 khách là khách thật với 67.409 điểm**. Họ hiện 0 visit chỉ vì đợt tạo lại mã tích điểm ngày 10/25/2025.

## 2. Đề xuất

**Chuẩn hoá 2 công cụ thành bộ công cụ chính thức của đội support, và triển khai theo 3 giai đoạn.**

**Các thành phần đã hoàn thành:**

| Thành phần | Chức năng |
|---|---|
| **dbgit** (1 file `.exe`, chạy offline, giao diện tiếng Việt) | So sánh 2 file DB tới từng dòng, từng ô, từng trường JSON. **Merge có chọn lọc**: tick cả bảng, từng dòng, từng cột hoặc từng trường JSON để lấy từ B sang A. Có xem trước, cảnh báo ảnh hưởng tới bảng khác, tự sao lưu trước khi ghi. |
| **Bộ query hỗ trợ** (15 tình huống, thư mục `support/`) | Lỗi giờ hệ thống, tra cứu và dọn khách hàng, điểm thưởng, gift card, đối chiếu bill và thẻ, chấm công, lịch hẹn, liên kết hỏng. Mỗi mục theo mẫu **tạo index tạm → xem trước → sửa → xoá index**. |

**Lộ trình:**

1. **Hoàn thiện (trước khi phát hành):**
   - test `dbgit.exe` trên máy Windows thật (hiện mới test trên Linux);
   - ký số file `.exe`;
   - tạo pull request và merge code vào nhánh chính.
2. **Chạy thử:** 2–3 nhân viên support dùng cho các case thật trong khoảng 2–4 tuần, ghi nhận lỗi và nhu cầu bổ sung.
3. **Mở rộng:** đào tạo toàn đội, đưa quy trình "sao lưu → so sánh → xem trước → áp dụng" thành bắt buộc. Sau đó phát triển phần báo cáo (đã có sẵn nền lịch sử thay đổi ở backend).

## 3. Lợi ích

**Lợi ích chính là giảm rủi ro mất dữ liệu khách. Lợi ích phụ là tiết kiệm thời gian và giữ lại kiến thức trong đội.**

- **An toàn dữ liệu:** mọi lần ghi đều có sao lưu, xem trước và cảnh báo liên kết. Case Adorn cho thấy công cụ giúp tránh xoá nhầm 997 khách thật cùng 67.409 điểm.
- **Nhanh hơn rõ rệt:**
  - query có index tạm chạy trong **khoảng 1 ms thay vì 1,3 giây** trên DB mẫu, và DB càng lớn thì chênh càng nhiều;
  - so sánh 2 DB khoảng 18 MB mất dưới 1 giây.
- **Chính xác hơn:**
  - thay đổi trong mảng JSON được nhận diện theo tên phần tử. Ví dụ thêm nhóm dịch vụ chỉ hiện **1 thay đổi**, thay vì hàng trăm dòng "xoá rồi thêm";
  - bảng không có khoá (`Service`) hiện đúng là "sửa", không còn báo nhầm thành "xoá + thêm".
- **Chuẩn hoá và giữ kiến thức:** cách chẩn đoán lỗi (ví dụ lỗi "Check System DateTime") và cấu trúc dữ liệu POS được ghi thành tài liệu. Nhân viên mới dùng được ngay.
- **Chất lượng kiểm chứng được:**
  - code theo Clean Architecture, có unit test và integration test đều pass, đã test đầu-cuối trên trình duyệt;
  - bộ query chạy 0 lỗi, và chạy xong cấu trúc DB giữ nguyên.

## 4. Chi phí

**Chi phí triển khai thấp vì không cần máy chủ hay license. Chi phí chính là thời gian test, đào tạo và bảo trì.**

| Hạng mục | Chi phí | Ghi chú |
|---|---|---|
| Phát triển phiên bản hiện tại | đã hoàn thành | code đã lưu trên GitHub |
| Hạ tầng, license | **$0** | chạy local trên máy support, công nghệ miễn phí (Go, SQLite) |
| Chứng chỉ ký số file `.exe` | khoảng $200–500/năm | *ước tính*, tuỳ nhà cung cấp |
| Test trên Windows và chạy thử | khoảng 2–4 tuần, 2–3 người | *ước tính*, làm song song với công việc support |
| Đào tạo | khoảng 1–2 giờ mỗi người | *ước tính* |
| Bảo trì | theo nhu cầu | chủ yếu khi app POS đổi cấu trúc DB |

## 5. Ảnh hưởng phụ (side impact)

**Có một số ảnh hưởng phụ đã biết. Tất cả đều kiểm soát được bằng quy trình, nhưng cần nói rõ với đội và với tiệm.**

- **Phải đóng POS khi áp dụng thay đổi**, vì file DB được ghi lại toàn bộ. Tiệm sẽ gián đoạn vài phút, nên làm ngoài giờ mở cửa.
- **Windows SmartScreen cảnh báo** khi file chưa được ký số, có thể làm tiệm hoặc nhân viên lo ngại.
- **Phân tích liên kết giữa các bảng là suy luận tự động**, từ tên cột, dữ liệu và trigger, nên có thể sai ở cấu trúc lạ. Đã có màn hình chỉnh tay, nhưng người dùng cần hiểu đây là gợi ý.
- **Rowid của bảng không có khoá:** nếu DB từng bị chạy VACUUM, các bảng `Service`, `Info` có thể báo thay đổi giả. Có cách chuyển về so sánh theo nội dung.
- **Merge có chọn lọc có thể chọn thiếu.** Ví dụ lấy nhóm dịch vụ mới nhưng không lấy thay đổi `index` thì sẽ có 2 nhóm trùng thứ tự. Màn hình xem trước có cảnh báo, nhưng quyết định cuối cùng vẫn là của người dùng.
- **Index tạm** làm file to thêm vài trăm KB, không ảnh hưởng tới app POS.
- **Code dự trữ:** các tính năng lịch sử, nhánh, merge 3 chiều đã ẩn khỏi giao diện nhưng vẫn còn trong code, sẽ tốn thêm công bảo trì cho tới khi dùng lại cho phần báo cáo.
- **Quan hệ với vendor POS:** sửa DB bằng công cụ ngoài app có thể ảnh hưởng tới cam kết hỗ trợ của nhà cung cấp. Nên trao đổi trước với vendor.

## 6. Vấn đề bảo mật dữ liệu

**Bản thân công cụ được thiết kế để không đưa dữ liệu ra ngoài. Rủi ro chính nằm ở khâu sao chép và chuyển file DB, nên cần quy định riêng.**

- **Dữ liệu nhạy cảm trong DB:**
  - tên, số điện thoại, ngày sinh của khách (khoảng 5.800 khách ở một tiệm);
  - giao dịch thẻ gồm 4 số cuối, tên trên thẻ, mã chấp thuận (chưa thấy số thẻ đầy đủ);
  - chữ ký mua gift card.
- **Thiết kế bảo mật của dbgit:**
  - chạy hoàn toàn offline và chỉ nhận kết nối từ chính máy đó (127.0.0.1);
  - có chặn truy cập từ tên miền lạ (DNS rebinding) và chặn request ghi giả mạo (CSRF);
  - không gửi dữ liệu lên Internet.
- **Rủi ro cần quản lý:**
  - bản sao lưu tự động (`.dbgit/backup`) và file CSV danh sách SMS chứa đầy đủ thông tin khách;
  - DB thường bị copy ra khỏi máy tiệm qua phần mềm điều khiển từ xa. Trong quá trình phát triển, DB thật của tiệm đã được tải lên môi trường làm việc cloud để phân tích.
- **Đề xuất quy định:**
  - ưu tiên chạy công cụ **ngay trên máy tiệm**, chỉ gửi ra ngoài **số liệu tổng hợp**;
  - dùng **DB mẫu đã ẩn thông tin khách** cho phát triển và đào tạo;
  - khi bắt buộc chuyển file: nén có mật khẩu, gửi qua kênh nội bộ, **xoá bản sao sau khi đóng case**;
  - dọn thư mục sao lưu định kỳ;
  - gửi SMS phải tôn trọng opt-out và blacklist theo quy định tại Mỹ (TCPA).
