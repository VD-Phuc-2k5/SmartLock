-- Khuôn mặt được lưu trên mạch theo UID thẻ, nên số mẫu ghi theo thẻ.
-- User "đã đăng ký khuôn mặt" = có ít nhất một thẻ có mẫu (tính khi đọc).
ALTER TABLE cards ADD COLUMN face_samples INT NOT NULL DEFAULT 0;
ALTER TABLE users DROP COLUMN face_enrolled;
ALTER TABLE users DROP COLUMN face_samples;
