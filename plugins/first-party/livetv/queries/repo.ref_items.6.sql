-- name: repo.ref_items.6
-- mode: read
-- scope: collection $1
-- tables: collection_items, series_episodes, videos
SELECT v.id, v.title, v.duration_sec, v.published_at, v.created_at, se.series_id,
           COALESCE(se.season_override, se.season) AS season,
           COALESCE(se.episode_override, se.episode, se.absolute_number) AS episode
    FROM videos v LEFT JOIN series_episodes se ON se.video_id = v.id JOIN collection_items ci ON ci.video_id = v.id WHERE ci.collection_id = $1 AND v.deleted_at IS NULL AND v.duration_sec > 0 ORDER BY ci.position, v.title, v.id
