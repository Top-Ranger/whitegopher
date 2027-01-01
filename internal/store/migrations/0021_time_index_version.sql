ALTER TABLE objects ADD COLUMN time_index_version INT NOT NULL DEFAULT 1 AFTER last_occ;
