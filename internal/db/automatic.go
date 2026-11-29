package db

import (
	"fmt"
	"strings"
)

// Automatic writes: lookups (TMDb, MusicBrainz, Open Library, Comic Vine)
// and CineVault Cache records change a title's fields only where the user
// lets them. The SQL below runs as
//
//	UPDATE titles t SET … FROM libraries l WHERE t.id = $1 AND l.id = t.library_id
//
// so every SET expression can see the title (t) and its library (l).

// auto returns the SQL to set column col from newExpr in an automatic write.
// The current value stays when:
//   - the whole title is locked ('*' in locked_fields)
//   - field (the name the edit API and locks use) was edited by hand
//   - the library prefers its files' metadata and col already has a value,
//     so the lookup only fills a gap
//
// field may name several locks, comma-separated ("name,sort_name"): any of
// them keeps the value.
func auto(col, field, newExpr string) string {
	var locks []string
	for _, f := range strings.Split(field, ",") {
		locks = append(locks, fmt.Sprintf("'%s' = ANY(t.locked_fields)", strings.TrimSpace(f)))
	}
	return fmt.Sprintf("CASE WHEN '*' = ANY(t.locked_fields) OR %s"+
		" OR (l.prefer_local_metadata AND COALESCE(t.%s::text, '') NOT IN ('', '{}', '[]', 'null'))"+
		" THEN t.%s ELSE %s END", strings.Join(locks, " OR "), col, col, newExpr)
}

// set is one column of an automatic write: its field name for locks, and
// the new value's SQL.
type set struct{ col, field, expr string }

// automaticUpdate builds the UPDATE for an automatic write of the given
// columns; extra are plain assignments (IDs, match status) that always apply.
func automaticUpdate(sets []set, extra ...string) string {
	parts := make([]string, 0, len(sets)+len(extra)+1)
	for _, s := range sets {
		parts = append(parts, s.col+" = "+auto(s.col, s.field, s.expr))
	}
	parts = append(parts, extra...)
	parts = append(parts, "updated_at = now()")
	return "UPDATE titles t SET\n\t" + strings.Join(parts, ",\n\t") +
		"\nFROM libraries l WHERE t.id = $1 AND l.id = t.library_id"
}

// sqlSaveCredits stores a title's TMDb cast and directors.
var sqlSaveCredits = automaticUpdate([]set{
	{"cast_members", "cast", "$2::jsonb"},
	{"directors", "directors", "$3::text[]"},
})

// sqlSaveAgeRatings stores a title's TMDb age ratings.
var sqlSaveAgeRatings = automaticUpdate([]set{
	{"content_ratings", "content_rating", "$2::jsonb"},
})

// sqlNewTMDb is true while saving a TMDb match for a title matched to
// another TMDb ID before (Fix Match): a new cache key, so the cache state
// starts over, and the year is the new match's.
const sqlNewTMDb = `(t.tmdb_id IS NOT NULL AND t.tmdb_id IS DISTINCT FROM $2)`

// sqlSaveMatch stores a TMDb match. The year a first match finds only fills
// a gap (TMDb's full date is in release_date); a different match brings its
// own year. Scans find titles by their files' year, which never changes.
var sqlSaveMatch = automaticUpdate([]set{
	{"name", "name", "$4"},
	{"sort_name", "name,sort_name", "$5"},
	{"original_title", "original_title", "NULLIF($6, '')"},
	{"overview", "overview", "NULLIF($7, '')"},
	{"tagline", "tagline", "NULLIF($8, '')"},
	{"release_date", "release_date", "NULLIF($9::text, '')::date"},
	{"year", "year", "CASE WHEN " + sqlNewTMDb + " THEN COALESCE(NULLIF($10::integer, 0), t.year) ELSE COALESCE(t.year, NULLIF($10::integer, 0)) END"},
	{"runtime_minutes", "runtime", "NULLIF($11::integer, 0)"},
	{"poster_path", "poster", "NULLIF($12, '')"},
	{"backdrop_path", "backdrop", "NULLIF($13, '')"},
	{"genres", "genres", "$14::text[]"},
	{"rating", "rating", "NULLIF($15::float8, 0)::numeric(3, 1)"},
	{"collection_tmdb_id", "collection", "NULLIF($16::integer, 0)"},
	{"collection_name", "collection", "NULLIF($17, '')"},
	{"cast_members", "cast", "$18::jsonb"},
	{"directors", "directors", "$19::text[]"},
	{"content_ratings", "content_rating", "$20::jsonb"},
},
	"tmdb_id = $2", "imdb_id = NULLIF($3, '')",
	"match_status = 'matched'", "match_error = NULL", "matched_at = now()",
	"cache_state = CASE WHEN "+sqlNewTMDb+" THEN 'none' ELSE cache_state END",
	"cache_version = CASE WHEN "+sqlNewTMDb+" THEN 0 ELSE cache_version END",
	"cache_checked_at = CASE WHEN "+sqlNewTMDb+" THEN NULL ELSE cache_checked_at END",
	"cache_retry_at = CASE WHEN "+sqlNewTMDb+" THEN NULL ELSE cache_retry_at END",
	"cache_error = CASE WHEN "+sqlNewTMDb+" THEN NULL ELSE cache_error END",
	"cache_withdrawn = CASE WHEN "+sqlNewTMDb+" THEN false ELSE cache_withdrawn END",
	"cache_sources = CASE WHEN "+sqlNewTMDb+" THEN NULL ELSE cache_sources END",
	"contributed_hash = CASE WHEN "+sqlNewTMDb+" THEN NULL ELSE contributed_hash END",
	// Another show's episode orders and TVDB series differ.
	"episode_order = CASE WHEN "+sqlNewTMDb+" THEN NULL ELSE episode_order END",
	"match_checked_at = now()")

// sqlApplyDetails writes a CineVault Cache record's details (decision
// 0004). An empty value never clears a field.
var sqlApplyDetails = automaticUpdate([]set{
	{"original_title", "original_title", "COALESCE(NULLIF($2, ''), t.original_title)"},
	{"overview", "overview", "COALESCE(NULLIF($3, ''), t.overview)"},
	{"tagline", "tagline", "COALESCE(NULLIF($4, ''), t.tagline)"},
	{"release_date", "release_date", "COALESCE(NULLIF($5::text, '')::date, t.release_date)"},
	{"runtime_minutes", "runtime", "COALESCE(NULLIF($6::integer, 0), t.runtime_minutes)"},
	{"genres", "genres", "CASE WHEN cardinality($7::text[]) > 0 THEN $7::text[] ELSE t.genres END"},
	{"collection_tmdb_id", "collection", "COALESCE(NULLIF($8::integer, 0), t.collection_tmdb_id)"},
	{"collection_name", "collection", "COALESCE(NULLIF($9, ''), t.collection_name)"},
	{"cast_members", "cast", "COALESCE($10::jsonb, t.cast_members)"},
	{"directors", "directors", "CASE WHEN cardinality($11::text[]) > 0 THEN $11::text[] ELSE t.directors END"},
}, "imdb_id = COALESCE(NULLIF($12, ''), t.imdb_id)")
