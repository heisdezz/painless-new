-- Migration V4: Add is_favorite column and index.
ALTER TABLE media_items ADD COLUMN is_favorite INTEGER NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_media_favorite ON media_items(is_favorite);