DROP INDEX IF EXISTS idx_announcements_push_pending;
ALTER TABLE announcements DROP COLUMN IF EXISTS push_sent_at;
DROP TABLE IF EXISTS user_push_tokens;
