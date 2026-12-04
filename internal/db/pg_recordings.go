package db

import (
	"context"

	"github.com/JustinTDCT/CineVault/internal/acoustid"
	"github.com/JustinTDCT/CineVault/internal/analysis"
	"github.com/jackc/pgx/v5"
)

// Recordings and fingerprints (migration 0030; README "Recordings and
// fingerprints").

// sqlRecordingOf is a file's MusicBrainz recording (v, t): its own, found by
// fingerprint, else a music video title's match.
const sqlRecordingOf = `COALESCE(v.mb_recording_id, CASE WHEN t.media_type = 'musicvideo' THEN t.mb_recording_id END)`

// FingerprintDue implements acoustid.Store: songs and music videos present
// on disk never fingerprinted, or not matched and last tried a while ago,
// oldest first, in libraries where identifying songs by their sound is on
// (the library's own choice, else its kind's in byType).
func (d *DB) FingerprintDue(ctx context.Context, byType map[string]bool, limit int) ([]acoustid.Job, error) {
	rows, err := d.Pool.Query(ctx, `
		SELECT v.id, v.path, COALESCE(t.mb_recording_id, ''), COALESCE(t.mb_release_group_id, ''), COALESCE(tr.name, t.name)
		FROM versions v JOIN editions e ON e.id = v.edition_id JOIN titles t ON t.id = e.title_id
		JOIN libraries l ON l.id = t.library_id
		LEFT JOIN tracks tr ON tr.id = v.track_id
		WHERE t.media_type IN ('music', 'musicvideo') AND v.missing_since IS NULL
		  AND COALESCE((l.analysis->>'`+analysis.Fingerprint+`')::boolean, ($2::jsonb->>l.media_type)::boolean, false)
		  AND (v.fp_checked_at IS NULL
		       OR (v.fp_state = 'ambiguous' AND v.fp_checked_at < now() - interval '7 days')
		       OR (v.fp_state IN ('not_found', 'failed') AND v.fp_checked_at < now() - interval '30 days'))
		ORDER BY v.fp_checked_at NULLS FIRST, v.id
		LIMIT $1`, limit, byType)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (acoustid.Job, error) {
		var j acoustid.Job
		err := r.Scan(&j.VersionID, &j.Path, &j.TitleRecording, &j.ReleaseGroup, &j.Song)
		return j, err
	})
}

// SaveFingerprint implements acoustid.Store: a file's recording ("" when
// none) and how its lookup went, then any mark the cache has for it.
func (d *DB) SaveFingerprint(ctx context.Context, versionID int64, recordingID, state string) error {
	_, err := d.Pool.Exec(ctx, `UPDATE versions SET mb_recording_id = NULLIF($2, ''), fp_state = $3, fp_checked_at = now()
		WHERE id = $1`, versionID, recordingID, state)
	if err != nil {
		return err
	}
	_, err = d.Pool.Exec(ctx, sqlApplySharedMarks+` AND v.id = $1`, versionID)
	return err
}

// sqlApplySharedMarks sets explicit_shared on files from their title's
// cache record (cache_extra.recordings), matched by recording.
const sqlApplySharedMarks = `
	UPDATE versions v SET explicit_shared = (
		SELECT (m->>'explicit')::boolean
		FROM editions e JOIN titles t ON t.id = e.title_id,
		     jsonb_array_elements(CASE WHEN jsonb_typeof(t.cache_extra->'recordings') = 'array'
		                               THEN t.cache_extra->'recordings' ELSE '[]'::jsonb END) m
		WHERE e.id = v.edition_id AND m->>'mbid' = ` + sqlRecordingOf + `
		LIMIT 1)
	WHERE true`

// ApplySharedMarks sets a title's files' shared explicit marks from its
// cache record, after the record changes.
func (d *DB) ApplySharedMarks(ctx context.Context, titleID int64) error {
	_, err := d.Pool.Exec(ctx, sqlApplySharedMarks+` AND v.edition_id IN (SELECT id FROM editions WHERE title_id = $1)`, titleID)
	return err
}

// FingerprintCounts are songs' and music videos' fingerprint states.
type FingerprintCounts struct {
	Matched   int `json:"matched"`
	NotFound  int `json:"not_found"`
	Ambiguous int `json:"ambiguous"`
	Failed    int `json:"failed"`
	Waiting   int `json:"waiting"`
}

// FingerprintCounts counts files by fingerprint state.
func (d *DB) FingerprintCounts(ctx context.Context) (FingerprintCounts, error) {
	var c FingerprintCounts
	err := d.Pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE v.fp_state = 'matched'), count(*) FILTER (WHERE v.fp_state = 'not_found'),
		       count(*) FILTER (WHERE v.fp_state = 'ambiguous'),
		       count(*) FILTER (WHERE v.fp_state = 'failed'), count(*) FILTER (WHERE v.fp_checked_at IS NULL)
		FROM versions v JOIN editions e ON e.id = v.edition_id JOIN titles t ON t.id = e.title_id
		WHERE t.media_type IN ('music', 'musicvideo') AND v.missing_since IS NULL`).
		Scan(&c.Matched, &c.NotFound, &c.Ambiguous, &c.Failed, &c.Waiting)
	return c, err
}

// AnalysisAnywhere says whether any library a task applies to has it on:
// its own choice, else its kind's in byType.
func (d *DB) AnalysisAnywhere(ctx context.Context, task string, byType map[string]bool) (bool, error) {
	t, ok := analysis.Find(task)
	if !ok {
		return false, nil
	}
	var on bool
	err := d.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM libraries
		WHERE media_type = ANY($3) AND COALESCE((analysis->>$1)::boolean, ($2::jsonb->>media_type)::boolean, false))`, task, byType, t.MediaTypes).Scan(&on)
	return on, err
}
