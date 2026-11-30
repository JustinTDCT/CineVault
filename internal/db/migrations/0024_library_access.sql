-- Who sees which library (accounts-and-sharing spec §4, phase 2). A missing
-- row is "view": everyone sees every library until told otherwise. The
-- owner and admins see and edit everything regardless.
CREATE TABLE library_access (
    user_id     bigint NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    library_id  bigint NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    level       text NOT NULL CHECK (level IN ('none', 'view', 'edit')),
    PRIMARY KEY (user_id, library_id)
);
