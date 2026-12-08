-- Email addresses must be unique: the application checks, but two
-- concurrent registrations could still insert a duplicate, which made
-- password reset and scheduling routing ambiguous. The database now
-- enforces it. Empty addresses become NULL: the column is nullable now,
-- so the unique index allows any number of users without one. Of
-- existing duplicates the oldest account keeps the address (what
-- UserByEmail returned so far); the others lose theirs and their
-- administrator can set a new one.
ALTER TABLE users MODIFY email VARCHAR(255) NULL DEFAULT NULL;
UPDATE users SET email = NULL WHERE email = '';
UPDATE users u JOIN (
    SELECT email, MIN(id) AS keep_id FROM users
    WHERE email IS NOT NULL GROUP BY email HAVING count(*) > 1
) d ON u.email = d.email AND u.id <> d.keep_id
SET u.email = NULL;
ALTER TABLE users DROP INDEX users_email, ADD UNIQUE KEY users_email (email);
