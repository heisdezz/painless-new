-- Migration V2: FTS5 trigram index over media_items for substring search.
CREATE VIRTUAL TABLE IF NOT EXISTS media_items_fts USING fts5(path, metadata, tokenize='trigram');

CREATE TRIGGER IF NOT EXISTS media_items_ai AFTER INSERT ON media_items
BEGIN
    INSERT INTO media_items_fts(rowid, path, metadata)
        VALUES (new.id, new.current_relative_path, COALESCE(new.metadata_json, ''));
END;
CREATE TRIGGER IF NOT EXISTS media_items_au AFTER UPDATE ON media_items
BEGIN
    DELETE FROM media_items_fts WHERE rowid = old.id;
    INSERT INTO media_items_fts(rowid, path, metadata)
        VALUES (old.id, new.current_relative_path, COALESCE(new.metadata_json, ''));
END;
CREATE TRIGGER IF NOT EXISTS media_items_ad AFTER DELETE ON media_items
BEGIN
    DELETE FROM media_items_fts WHERE rowid = old.id;
END;

INSERT INTO media_items_fts(rowid, path, metadata)
    SELECT id, current_relative_path, COALESCE(metadata_json, '') FROM media_items;
