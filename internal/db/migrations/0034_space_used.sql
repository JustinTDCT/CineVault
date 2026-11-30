-- 0034: space used per library (Settings → Libraries). Each file's inode,
-- so a file reached by two paths (a hard link, a symlinked or bind-mounted
-- folder, a share mounted twice) counts once, together with its
-- fingerprint; and when each library's last whole scan ended. Both are
-- filled by the next scan.
ALTER TABLE versions ADD COLUMN inode bigint;
ALTER TABLE libraries ADD COLUMN scanned_at timestamptz;
