package db

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/JustinTDCT/CineVault/internal/analysis"
	"github.com/JustinTDCT/CineVault/internal/phash"
)

// Perceptual hashes of videos (migration 0040, Settings → Analysis →
// Gather pHash). A file is due when its library gathers automatically and
// it hasn't been hashed (or changed size since), when its library deep
// scans and it hasn't been, or when it was queued by hand (Run now). A file
// that couldn't be hashed is tried again after 30 days.

// sqlPHashDue's conditions, shared with the counts: $1 the libraries that
// gather automatically, $2 those that also deep scan, $3 the media types.
const sqlPHashScope = `
	FROM versions v JOIN editions e ON e.id = v.edition_id JOIN titles t ON t.id = e.title_id
	LEFT JOIN version_phash p ON p.version_id = v.id
	WHERE v.missing_since IS NULL AND t.media_type = ANY($3)`

const sqlPHashNeedQuick = `(p.quick IS NULL OR p.size_bytes <> v.size_bytes)`

const sqlPHashNeedDeep = `((COALESCE(p.want_deep, false) OR t.library_id = ANY($2)) AND (p.deep IS NULL OR p.size_bytes <> v.size_bytes))`

const sqlPHashWanted = `(COALESCE(p.queued, false) OR (t.library_id = ANY($1) AND (` + sqlPHashNeedQuick + ` OR ` + sqlPHashNeedDeep + `)))`

const sqlPHashResting = `(p.state = 'failed' AND NOT p.queued AND p.size_bytes = v.size_bytes AND p.updated_at > now() - interval '30 days')`

func planArgs(plan phash.Plan) ([]int64, []int64) {
	q, d := plan.Quick, plan.Deep
	if q == nil {
		q = []int64{}
	}
	if d == nil {
		d = []int64{}
	}
	return q, d
}

// PHashDue implements phash.Store: files to hash, those queued by hand
// first, then in the order they were added.
func (d *DB) PHashDue(ctx context.Context, plan phash.Plan, limit int) ([]phash.Job, error) {
	q, deep := planArgs(plan)
	rows, err := d.Pool.Query(ctx, `
		SELECT v.id, v.path, v.size_bytes, COALESCE(v.duration_seconds, 0)::float8,
		       `+sqlPHashNeedQuick+`, `+sqlPHashNeedDeep+` AND t.media_type <> 'picture', t.media_type = 'picture'
		`+sqlPHashScope+` AND `+sqlPHashWanted+` AND NOT COALESCE(`+sqlPHashResting+`, false)
		ORDER BY COALESCE(p.queued, false) DESC, v.id
		LIMIT $4`, q, deep, analysis.PHashKinds, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (phash.Job, error) {
		var j phash.Job
		return j, r.Scan(&j.VersionID, &j.Path, &j.SizeBytes, &j.Duration, &j.NeedQuick, &j.NeedDeep, &j.Still)
	})
}

// SavePHash implements phash.Store. A file hashed again keeps the part
// not redone this time.
func (d *DB) SavePHash(ctx context.Context, r phash.Result) error {
	state, msg := "done", ""
	if r.Err != nil {
		state, msg = "failed", r.Err.Error()
	}
	var quick, deep []byte
	if r.Quick != nil {
		quick = phash.Pack(r.Quick)
	}
	if r.Deep != nil {
		deep = phash.Pack(r.Deep)
	}
	_, err := d.Pool.Exec(ctx, `
		INSERT INTO version_phash AS p (version_id, size_bytes, duration_seconds, quick, quick_at, deep, deep_step, deep_at, state, error)
		VALUES ($1, $2, $3, $4, CASE WHEN $4::bytea IS NULL THEN NULL ELSE now() END,
		        $5, CASE WHEN $5::bytea IS NULL THEN NULL ELSE $6::real END, CASE WHEN $5::bytea IS NULL THEN NULL ELSE now() END,
		        $7, NULLIF($8, ''))
		ON CONFLICT (version_id) DO UPDATE SET
		    -- a file that changed size loses the hashes of its old self
		    quick = COALESCE(EXCLUDED.quick, CASE WHEN p.size_bytes = EXCLUDED.size_bytes THEN p.quick END),
		    quick_at = COALESCE(EXCLUDED.quick_at, CASE WHEN p.size_bytes = EXCLUDED.size_bytes THEN p.quick_at END),
		    deep = COALESCE(EXCLUDED.deep, CASE WHEN p.size_bytes = EXCLUDED.size_bytes THEN p.deep END),
		    deep_step = COALESCE(EXCLUDED.deep_step, CASE WHEN p.size_bytes = EXCLUDED.size_bytes THEN p.deep_step END),
		    deep_at = COALESCE(EXCLUDED.deep_at, CASE WHEN p.size_bytes = EXCLUDED.size_bytes THEN p.deep_at END),
		    size_bytes = EXCLUDED.size_bytes, duration_seconds = EXCLUDED.duration_seconds,
		    state = EXCLUDED.state, error = EXCLUDED.error,
		    queued = false, want_deep = p.want_deep AND EXCLUDED.deep IS NULL AND EXCLUDED.state = 'done',
		    updated_at = now()`,
		r.VersionID, r.SizeBytes, r.Duration, quick, deep, r.DeepStep, state, msg)
	return err
}

// QueuePHash is Run now: the files of a library (or of one title) that
// lack hashes (or, with deep, a deep scan) are hashed next, whatever the
// settings say. It returns how many files were queued.
func (d *DB) QueuePHash(ctx context.Context, libraryID, titleID int64, deep bool) (int, error) {
	tag, err := d.Pool.Exec(ctx, `
		INSERT INTO version_phash AS p (version_id, size_bytes, state, queued, want_deep)
		SELECT v.id, v.size_bytes, 'done', true, $3
		FROM versions v JOIN editions e ON e.id = v.edition_id JOIN titles t ON t.id = e.title_id
		LEFT JOIN version_phash x ON x.version_id = v.id
		WHERE v.missing_since IS NULL AND t.media_type = ANY($4)
		  AND ($1::bigint = 0 OR t.library_id = $1) AND ($2::bigint = 0 OR t.id = $2)
		  AND (x.version_id IS NULL OR x.quick IS NULL OR x.size_bytes <> v.size_bytes OR x.state = 'failed'
		       OR ($3 AND x.deep IS NULL))
		ON CONFLICT (version_id) DO UPDATE SET queued = true, want_deep = p.want_deep OR EXCLUDED.want_deep`,
		libraryID, titleID, deep, analysis.PHashKinds)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// PHashCounts is how gathering pHashes is going, for Settings.
type PHashCounts struct {
	// Files is every video present; Hashed and Deep how many have quick
	// and deep hashes (of their current selves).
	Files  int `json:"files"`
	Hashed int `json:"hashed"`
	Deep   int `json:"deep"`
	Failed int `json:"failed"`
	// Waiting is how many are due now (automatically or by hand).
	Waiting int `json:"waiting"`
}

// PHashCounts counts files for Settings, given which libraries gather.
func (d *DB) PHashCounts(ctx context.Context, plan phash.Plan) (PHashCounts, error) {
	q, deep := planArgs(plan)
	var c PHashCounts
	err := d.Pool.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE p.quick IS NOT NULL AND p.size_bytes = v.size_bytes),
		       count(*) FILTER (WHERE p.deep IS NOT NULL AND p.size_bytes = v.size_bytes),
		       count(*) FILTER (WHERE p.state = 'failed' AND p.size_bytes = v.size_bytes),
		       count(*) FILTER (WHERE `+sqlPHashWanted+` AND NOT COALESCE(`+sqlPHashResting+`, false))
		`+sqlPHashScope, q, deep, analysis.PHashKinds).Scan(&c.Files, &c.Hashed, &c.Deep, &c.Failed, &c.Waiting)
	return c, err
}
