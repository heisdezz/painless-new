-- Migration V5: Add updated_at and deleted_media tombstones for paginated delta sync.

ALTER TABLE media_items ADD COLUMN updated_at TEXT;

UPDATE media_items
SET updated_at = COALESCE(strftime('%Y-%m-%dT%H:%M:%fZ', created_at), strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
WHERE updated_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_media_updated_id ON media_items(updated_at, id);

-- Limit FTS5 update trigger to indexed text columns so metadata-timestamp and
-- favorite/album updates neither collide with media_items_ai nor rewrite FTS5.
DROP TRIGGER IF EXISTS media_items_au;
CREATE TRIGGER media_items_au AFTER UPDATE OF current_relative_path, metadata_json ON media_items
BEGIN
    DELETE FROM media_items_fts WHERE rowid = old.id;
    INSERT INTO media_items_fts(rowid, path, metadata)
        VALUES (old.id, new.current_relative_path, COALESCE(new.metadata_json, ''));
END;

CREATE TRIGGER IF NOT EXISTS trg_media_items_inserted_at
AFTER INSERT ON media_items
FOR EACH ROW
WHEN NEW.updated_at IS NULL
BEGIN
    UPDATE media_items
    SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
    WHERE id = NEW.id;
END;

CREATE TRIGGER IF NOT EXISTS trg_media_items_updated_at
AFTER UPDATE ON media_items
FOR EACH ROW
WHEN NEW.updated_at IS OLD.updated_at
  AND (
    NEW.current_relative_path IS NOT OLD.current_relative_path OR
    NEW.album_id IS NOT OLD.album_id OR
    NEW.is_favorite IS NOT OLD.is_favorite OR
    NEW.metadata_json IS NOT OLD.metadata_json OR
    NEW.duration_seconds IS NOT OLD.duration_seconds
  )
BEGIN
    UPDATE media_items
    SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
    WHERE id = NEW.id;
END;

CREATE TABLE IF NOT EXISTS deleted_media (
    media_id INTEGER PRIMARY KEY,
    deleted_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_deleted_media_at ON deleted_media(deleted_at);

CREATE TRIGGER IF NOT EXISTS trg_media_items_deleted
AFTER DELETE ON media_items
FOR EACH ROW
BEGIN
    INSERT OR REPLACE INTO deleted_media(media_id, deleted_at)
    VALUES (OLD.id, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));
END;
