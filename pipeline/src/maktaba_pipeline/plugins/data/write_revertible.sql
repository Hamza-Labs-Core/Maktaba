-- A plugin's attributed write w (a plugin_writes row, not yet reverted) is still revertible
-- when its target still holds the value the plugin left: the test revertOne
-- (api/internal/plugins/purge.go) makes before it undoes one. Otherwise someone changed it
-- since, and undoing never touches it (Epic 62 story 62.06 §2).
--
-- One boolean expression over the alias w, Postgres only (third-party plugins write on
-- Postgres homes). Go embeds this file (shared/plugins/embed.go); the pipeline keeps a
-- checked copy (make plugins-sync) for the data delete stage's "changed since" records.
CASE
  WHEN w.target = 'videos' AND w.field = 'description' THEN EXISTS (
    SELECT 1 FROM videos v WHERE v.id = w.subject_id
      AND v.description IS NOT DISTINCT FROM
        (CASE WHEN jsonb_typeof(w.after) = 'string' THEN w.after #>> '{}' ELSE '' END))
  WHEN w.target = 'videos' AND w.field = 'poster_path' THEN EXISTS (
    SELECT 1 FROM videos v WHERE v.id = w.subject_id
      AND v.poster_path IS NOT DISTINCT FROM
        (CASE WHEN jsonb_typeof(w.after) = 'string' THEN w.after #>> '{}' ELSE '' END))
  WHEN w.target = 'videos' THEN EXISTS (
    SELECT 1 FROM videos v WHERE v.id = w.subject_id
      AND v.metadata #>> string_to_array(w.field, '.') =
        (CASE WHEN jsonb_typeof(w.after) = 'string' THEN w.after #>> '{}' ELSE '' END))
  WHEN w.target = 'video_tags' THEN EXISTS (
    SELECT 1 FROM video_tags vt JOIN tags t ON t.id = vt.tag_id
    WHERE vt.video_id = w.subject_id AND t.name_norm = w.field)
  WHEN w.target = 'subtitle_files' THEN EXISTS (
    SELECT 1 FROM subtitle_files s WHERE s.video_id = w.subject_id AND s.deleted_at IS NULL
      AND s.path = (CASE WHEN jsonb_typeof(w.after) = 'string' THEN w.after #>> '{}' ELSE '' END))
  WHEN w.target = 'chapters' THEN
    (SELECT COALESCE(jsonb_agg(jsonb_build_object('start_ms', CAST(round(c.start_sec * 1000) AS bigint),
        'title', c.title) ORDER BY c.seq), '[]'::jsonb)
       FROM chapters c WHERE c.video_id = w.subject_id AND c.source = 'plugin')
    = (SELECT COALESCE(jsonb_agg(jsonb_build_object('start_ms', COALESCE(e.v -> 'start_ms', '0'::jsonb),
        'title', COALESCE(e.v ->> 'title', '')) ORDER BY e.o), '[]'::jsonb)
       FROM jsonb_array_elements(CASE WHEN jsonb_typeof(w.after) = 'array' THEN w.after ELSE '[]'::jsonb END)
         WITH ORDINALITY AS e(v, o))
  ELSE false
END
