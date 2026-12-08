ALTER TABLE access_logs ADD COLUMN event_id TEXT;
CREATE UNIQUE INDEX access_logs_event_key ON access_logs (device_id, event_id);
