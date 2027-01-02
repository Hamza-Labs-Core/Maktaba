-- name: repo.ref_items.3
-- mode: read
-- scope: library $1
-- tables: series_episodes, videos
SELECT v.id, v.title, v.duration_sec, v.published_at, v.created_at, se.series_id,
           COALESCE(se.season_override, se.season) AS season,
           COALESCE(se.episode_override, se.episode, se.absolute_number) AS episode
    FROM videos v LEFT JOIN series_episodes se ON se.video_id = v.id WHERE v.deleted_at IS NULL AND v.duration_sec > 0 AND v.library_id = $1 ORDER BY v.title, v.id
