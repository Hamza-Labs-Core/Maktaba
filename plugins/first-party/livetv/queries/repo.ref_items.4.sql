-- name: repo.ref_items.4
-- mode: read
-- scope: series $1
-- tables: series_episodes, videos
SELECT v.id, v.title, v.duration_sec, v.published_at, v.created_at, se.series_id,
           COALESCE(se.season_override, se.season) AS season,
           COALESCE(se.episode_override, se.episode, se.absolute_number) AS episode
    FROM videos v LEFT JOIN series_episodes se ON se.video_id = v.id WHERE v.deleted_at IS NULL AND v.duration_sec > 0 AND se.series_id = $1 ORDER BY season, episode, v.title, v.id
