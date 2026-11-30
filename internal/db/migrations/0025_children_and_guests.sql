-- Children and guests (accounts-and-sharing spec §2–§4, phase 3).
-- A child has a parent and no email or password: it never signs a device
-- in, it's chosen on "Who's watching?". A guest signs in with its own email
-- and password and may have an end date.
ALTER TABLE users ADD COLUMN expires_at timestamptz;
ALTER TABLE users ADD CONSTRAINT users_child_shape
    CHECK (kind <> 'child' OR (email IS NULL AND password_hash IS NULL AND parent_id IS NOT NULL AND NOT is_admin));
ALTER TABLE users ADD CONSTRAINT users_guest_shape
    CHECK (kind <> 'guest' OR (email IS NOT NULL AND password_hash IS NOT NULL AND NOT is_admin));
ALTER TABLE users ADD CONSTRAINT users_parent_only_for_children
    CHECK (kind = 'child' OR parent_id IS NULL);
