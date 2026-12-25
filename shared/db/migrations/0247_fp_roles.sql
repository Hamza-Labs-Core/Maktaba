-- +goose Up
--
-- Slot 0247 - the Postgres roles of Maktaba's first-party plugins (Epic 54, story 54.24 §3;
-- Epic 62, story 62.07), written by tools/plugins/roles.py from the manifests (CI checks they
-- agree: roles.py check).
--
-- tv.maktaba.review (maktaba_fp_review) is new: the plugin that owns the review.words
-- component and its stage word_check (moved from the core, same name: queued jobs carry over).
-- It reads what word_check reads (transcripts and their lines, videos, libraries, series,
-- speakers, YouTube channels, the component switches its language packs follow, the queue's
-- jobs and done subjects of the backfill) and what the review screens of story 62.08 read
-- (search_terms, video_search_docs, language_packs); it writes word_flags, correction_rules,
-- vocabulary, vocab_pairs, eval_sets, eval_items and eval_runs (its data inventory) and,
-- for the screens' corrections, transcripts, transcript_segments and transcript_edits. All
-- other roles match slot 0244.
--
-- Where the migration may not make the role (no right to create roles) or not grant it (a
-- role another database's owner made on a shared Postgres), it says so with a NOTICE and goes
-- on: the worker then runs those stages in-process (plugins/native.py, role_unusable).
--
-- Each role's block first takes cluster_nodes in EXCLUSIVE mode: a machine logging in during
-- the update grants its copy the update's new tables (cluster_copy_publication, under a share
-- lock on cluster_nodes), and a GRANT and a REVOKE on one table at once fail with "tuple
-- concurrently updated".
--
-- Additive: roles and grants only; no table is made, moved or rewritten, and an older release
-- never uses the new role.
--
-- tv.maktaba.classify: maktaba_fp_classify
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_classify') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_classify: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_classify NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_classify';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_classify';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_classify;
    FOREACH t IN ARRAY ARRAY['app_settings', 'libraries', 'media_metadata_enrichment', 'processing_jobs', 'transcript_segments', 'transcripts', 'video_signals', 'videos', 'youtube_channels', 'youtube_playlist_items', 'youtube_playlists', 'youtube_videos'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_classify', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['books', 'clip_checks', 'clip_group_items', 'clip_groups', 'episode_tags', 'promo_links', 'season_style', 'season_tags', 'series', 'series_books', 'series_episodes', 'series_seasons', 'tag_checks', 'topic_collections', 'topic_items', 'video_topic_tags'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_classify', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_classify', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_classify TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_classify TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_classify TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_classify: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.convert: maktaba_fp_convert
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_convert') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_convert: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_convert NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_convert';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_convert';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_convert;
    FOREACH t IN ARRAY ARRAY['libraries', 'media_info', 'processing_jobs'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_convert', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['audio_tracks', 'file_actions', 'video_copies', 'videos'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_convert', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_convert', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_convert TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_convert TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_convert TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_convert: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.core-media: maktaba_fp_core_media
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_core_media') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_core_media: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_core_media NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_core_media';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_core_media';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_core_media;
    FOREACH t IN ARRAY ARRAY['app_settings', 'libraries', 'media_field_provenance', 'processing_jobs', 'transcripts'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_core_media', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['audio_tracks', 'item_checks', 'media_info', 'media_metadata_enrichment', 'series_seasons', 'video_copies', 'video_signals', 'videos', 'youtube_channel_libraries', 'youtube_channels', 'youtube_playlist_items', 'youtube_playlists', 'youtube_source_decisions', 'youtube_sources', 'youtube_videos'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_core_media', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_core_media', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_core_media TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_core_media TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_core_media TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_core_media: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.dedup: maktaba_fp_dedup
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_dedup') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_dedup: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_dedup NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_dedup';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_dedup';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_dedup;
    FOREACH t IN ARRAY ARRAY['audio_tracks', 'libraries', 'media_info', 'media_metadata_enrichment', 'playback_state', 'processing_jobs', 'user_favorites', 'user_playlist_items', 'video_signals'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_dedup', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['duplicate_groups', 'duplicate_members', 'file_actions', 'video_copies', 'videos'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_dedup', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_dedup', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_dedup TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_dedup TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_dedup TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_dedup: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.livetv: maktaba_fp_livetv
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_livetv') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_livetv: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_livetv NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_livetv';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_livetv';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_livetv;
    FOREACH t IN ARRAY ARRAY['app_settings', 'channel_art_overrides', 'clip_group_items', 'clip_groups', 'collection_items', 'episode_tags', 'job_stages', 'libraries', 'media_metadata_enrichment', 'processing_jobs', 'promo_links', 'season_style', 'season_tags', 'series', 'series_episodes', 'series_seasons', 'tv_slots', 'video_topic_tags', 'videos', 'youtube_channels', 'youtube_videos'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_livetv', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['channel_plans', 'channel_programs', 'channel_schedule_state', 'channels', 'external_links', 'filler_items', 'filler_pools', 'tv_change_events', 'tv_changes', 'tv_release_channels', 'tv_releases', 'tv_routing', 'tv_sched_gen_seq'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_livetv', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_livetv', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_livetv TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_livetv TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_livetv TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_livetv: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.livetv-slots: maktaba_fp_livetv_slots
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_livetv_slots') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_livetv_slots: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_livetv_slots NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_livetv_slots';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_livetv_slots';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_livetv_slots;
    FOREACH t IN ARRAY ARRAY['app_settings', 'channel_art_overrides', 'channel_plans', 'collection_items', 'filler_items', 'filler_pools', 'job_stages', 'series', 'series_episodes', 'tv_slots', 'videos'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_livetv_slots', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['channel_programs', 'channel_schedule_state', 'channels', 'external_links', 'tv_change_events', 'tv_changes', 'tv_release_channels', 'tv_releases', 'tv_routing', 'tv_sched_gen_seq'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_livetv_slots', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_livetv_slots', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_livetv_slots TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_livetv_slots TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_livetv_slots TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_livetv_slots: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.plex: maktaba_fp_plex
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_plex') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_plex: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_plex NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_plex';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_plex';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_plex;
    FOREACH t IN ARRAY ARRAY['app_settings', 'channel_schedule_state', 'channels', 'hdhr_device'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_plex', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['plex_livetv_state'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_plex', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_plex', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_plex TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_plex TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_plex TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_plex: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.repair: maktaba_fp_repair
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_repair') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_repair: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_repair NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_repair';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_repair';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_repair;
    FOREACH t IN ARRAY ARRAY['app_settings', 'media_metadata_enrichment', 'processing_jobs'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_repair', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['item_requests', 'video_repairs', 'videos'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_repair', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_repair', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_repair TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_repair TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_repair TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_repair: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.review: maktaba_fp_review
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_review') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_review: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_review NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_review';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_review';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_review;
    FOREACH t IN ARRAY ARRAY['app_settings', 'component_meta', 'component_overrides', 'components', 'language_packs', 'libraries', 'processing_done_subjects', 'processing_jobs', 'search_terms', 'series', 'speakers', 'video_search_docs', 'videos', 'youtube_channels'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_review', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['correction_rules', 'eval_items', 'eval_runs', 'eval_sets', 'transcript_edits', 'transcript_segments', 'transcripts', 'vocab_pairs', 'vocabulary', 'word_flags'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_review', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_review', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_review TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_review TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_review TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_review: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.semantic-search: maktaba_fp_semantic_search
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_semantic_search') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_semantic_search: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_semantic_search NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_semantic_search';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_semantic_search';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_semantic_search;
    FOREACH t IN ARRAY ARRAY['libraries', 'semantic_store_state', 'transcript_segments', 'transcripts', 'videos'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_semantic_search', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['chapters', 'library_topics', 'segment_embeddings', 'video_embeddings', 'video_topics'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_semantic_search', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_semantic_search', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_semantic_search TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_semantic_search TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_semantic_search TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_semantic_search: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.subtitles: maktaba_fp_subtitles
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_subtitles') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_subtitles: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_subtitles NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_subtitles';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_subtitles';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_subtitles;
    FOREACH t IN ARRAY ARRAY['transcript_segments', 'transcripts', 'videos'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_subtitles', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['subtitle_files'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_subtitles', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_subtitles', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_subtitles TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_subtitles TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_subtitles TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_subtitles: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.thumbnails: maktaba_fp_thumbnails
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_thumbnails') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_thumbnails: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_thumbnails NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_thumbnails';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_thumbnails';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_thumbnails;
    FOREACH t IN ARRAY ARRAY['chapters', 'processing_jobs'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_thumbnails', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['videos'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_thumbnails', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_thumbnails', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_thumbnails TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_thumbnails TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_thumbnails TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_thumbnails: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.transcription: maktaba_fp_transcription
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_transcription') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_transcription: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_transcription NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_transcription';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_transcription';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_transcription;
    FOREACH t IN ARRAY ARRAY['app_settings', 'libraries', 'library_roots', 'media_info', 'processing_jobs', 'speakers', 'vocab_pairs', 'vocabulary'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_transcription', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['audio_cache', 'audio_tracks', 'relisten_attempts', 'transcribe_checkpoints', 'transcript_edits', 'transcript_segments', 'transcripts', 'videos', 'word_flags'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_transcription', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_transcription', sq);
        END LOOP;
    END LOOP;
    IF to_regclass('public.correction_rules') IS NOT NULL THEN
        EXECUTE 'GRANT SELECT, UPDATE ON correction_rules TO maktaba_fp_transcription';
    END IF;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_transcription TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_transcription TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_transcription TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_transcription: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- tv.maktaba.youtube: maktaba_fp_youtube
-- +goose StatementBegin
DO $$
DECLARE
    t text;
    sq text;
BEGIN
    -- machines' copy grants (cluster_copy_publication, under a share lock on
    -- cluster_nodes) wait: two grants on one table at once fail
    IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
        LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_youtube') THEN
        -- a home whose role may not create roles (Maktaba.app before its cluster
        -- bootstrap) has none: its stages run in-process (native.choose)
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_user
                       AND (rolsuper OR rolcreaterole)) THEN
            RAISE NOTICE 'maktaba_fp_youtube: not made (no right to create roles)';
            RETURN;
        END IF;
        CREATE ROLE maktaba_fp_youtube NOLOGIN NOINHERIT;
    END IF;
    EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_youtube';
    EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_youtube';
    GRANT USAGE ON SCHEMA public TO maktaba_fp_youtube;
    FOREACH t IN ARRAY ARRAY['app_settings', 'job_stages', 'libraries', 'media_metadata_enrichment', 'processing_jobs', 'series_episodes'] LOOP
        -- a table made later (segment_embeddings, with pgvector) is granted then
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT ON %I TO maktaba_fp_youtube', t);
    END LOOP;
    FOREACH t IN ARRAY ARRAY['file_actions', 'video_copies', 'videos', 'youtube_channels', 'youtube_downloads', 'youtube_playlist_items', 'youtube_playlists', 'youtube_sources', 'youtube_videos'] LOOP
        CONTINUE WHEN to_regclass(format('public.%I', t)) IS NULL;
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO maktaba_fp_youtube', t);
        -- the table's own sequences (serial and identity columns)
        FOR sq IN SELECT s.relname FROM pg_class s JOIN pg_depend d ON d.objid = s.oid
                  JOIN pg_class c ON c.oid = d.refobjid
                 WHERE s.relkind = 'S' AND c.relname = t LOOP
            EXECUTE format('GRANT USAGE, SELECT, UPDATE ON SEQUENCE %I TO maktaba_fp_youtube', sq);
        END LOOP;
    END LOOP;
    -- every machine's API may SET ROLE to it; membership alone gives no right
    -- (a role made by another database's owner on a shared Postgres may not be ours to
    -- grant: then this home's stages run in-process, native.choose)
    BEGIN
        EXECUTE format('GRANT maktaba_fp_youtube TO %I', current_user);
        IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_worker') THEN
            BEGIN
                EXECUTE 'GRANT maktaba_fp_youtube TO maktaba_worker WITH INHERIT FALSE';
            EXCEPTION WHEN syntax_error THEN
                EXECUTE 'GRANT maktaba_fp_youtube TO maktaba_worker';
            END;
        END IF;
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'maktaba_fp_youtube: not ours to grant';
    END;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    -- slot 0244 had no review role: the role stays (a role is the cluster's, not this
    -- database's), with no right on any table
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'maktaba_fp_review') THEN
        -- machines' copy grants wait, as in the Up's role blocks
        IF to_regclass('public.cluster_nodes') IS NOT NULL THEN
            LOCK TABLE cluster_nodes IN EXCLUSIVE MODE;
        END IF;
        BEGIN
            EXECUTE 'REVOKE ALL ON ALL TABLES IN SCHEMA public FROM maktaba_fp_review';
            EXECUTE 'REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM maktaba_fp_review';
        EXCEPTION WHEN insufficient_privilege THEN
            RAISE NOTICE 'maktaba_fp_review: not ours to revoke';
        END;
    END IF;
END;
$$;
-- +goose StatementEnd
