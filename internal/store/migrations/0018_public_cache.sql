-- Cached rendering of a public feed (/public/<token>.ics|.vcf): one row per
-- collection. key_hash covers everything the rendered bytes depend on besides
-- the object data (slug, display name, color, sync sequence), so any change
-- simply misses and regenerates. Rows are dropped with the collection
-- (cascade) or when the public link is turned off.
CREATE TABLE public_cache (
    collection_id BIGINT NOT NULL PRIMARY KEY,
    key_hash      CHAR(64) NOT NULL,
    data          LONGBLOB NOT NULL,
    cached_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT public_cache_collection FOREIGN KEY (collection_id) REFERENCES collections (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
