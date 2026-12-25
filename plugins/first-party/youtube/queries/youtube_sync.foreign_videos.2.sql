-- name: youtube_sync.foreign_videos.2
-- mode: read
-- scope: youtube_playlist $1, library $2
-- tables: youtube_channels, youtube_downloads, youtube_playlist_items, youtube_sources, youtube_videos
SELECT DISTINCT i.youtube_id AS y FROM youtube_playlist_items i JOIN youtube_videos v ON v.youtube_id = i.youtube_id JOIN youtube_channels c ON c.channel_id = v.channel_id WHERE i.playlist_id IN (SELECT value FROM json_each($1)) AND c.library_id IS NOT NULL AND c.library_id <> $2 AND NOT EXISTS (SELECT 1 FROM youtube_sources s  WHERE s.external_id = v.channel_id AND s.library_id = $2) AND NOT EXISTS (SELECT 1 FROM youtube_downloads d  WHERE d.youtube_id = v.youtube_id AND d.library_id = $2)
