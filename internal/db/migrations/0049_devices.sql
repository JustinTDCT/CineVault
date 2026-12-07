-- 0049: where signed-in devices were last seen, for the device lists
-- (Settings → My account, and everyone's in Settings → Remote access).
ALTER TABLE device_sessions ADD COLUMN id bigserial UNIQUE;
ALTER TABLE device_sessions ADD COLUMN last_ip text;
ALTER TABLE device_sessions ADD COLUMN last_home boolean NOT NULL DEFAULT true;
ALTER TABLE device_sessions ADD COLUMN user_agent text;
