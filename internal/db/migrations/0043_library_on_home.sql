-- 0043: whether a library's titles show in Home's Spotlight and Recently
-- added, chosen per library (Settings → Libraries → Settings…). NULL means
-- the kind's default: on, except personal, adult and picture libraries.
ALTER TABLE libraries ADD COLUMN on_home boolean;
