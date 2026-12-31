ALTER TABLE collection_shares ADD COLUMN description TEXT NOT NULL DEFAULT '' AFTER display_name;

UPDATE collection_shares sh JOIN collections c ON c.id = sh.collection_id
SET sh.description = c.description,
    sh.display_name = IF(sh.display_name = '', c.display_name, sh.display_name),
    sh.color = IF(sh.color = '', c.color, sh.color);

CREATE TABLE object_user_data (
    collection_id BIGINT NOT NULL,
    uri           VARCHAR(255) NOT NULL,
    user_id       BIGINT NOT NULL,
    etag          VARCHAR(64) NOT NULL,
    data          LONGBLOB NOT NULL,
    PRIMARY KEY (collection_id, uri, user_id),
    CONSTRAINT object_user_data_object FOREIGN KEY (collection_id, uri) REFERENCES objects (collection_id, uri) ON DELETE CASCADE,
    CONSTRAINT object_user_data_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE collection_notify (
    collection_id BIGINT NOT NULL,
    user_id       BIGINT NOT NULL,
    enabled       TINYINT(1) NOT NULL,
    PRIMARY KEY (collection_id, user_id),
    CONSTRAINT collection_notify_collection FOREIGN KEY (collection_id) REFERENCES collections (id) ON DELETE CASCADE,
    CONSTRAINT collection_notify_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
