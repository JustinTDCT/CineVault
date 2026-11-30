-- 0027: a child's "Require PIN to switch users". On (the default, as
-- before): leaving the child's profile needs a grown-up's PIN. Off: the
-- child can go back to Who's watching on their own.
ALTER TABLE users ADD COLUMN switch_needs_pin boolean NOT NULL DEFAULT true;
