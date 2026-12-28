// Story 11.3 — Video player.
//
// Real streaming handshake (api/internal/handlers/streaming):
//   POST   /api/stream/sessions { video_id }
//     -> { session_id, mode, manifest_url, direct_url, expires_at }
//   POST   /api/stream/sessions/{id}/progress { position_sec[, completed] }
//   DELETE /api/stream/sessions/{id}                       (teardown)
//
// HLS: native where the browser plays application/vnd.apple.mpegurl
// (Safari/iOS); elsewhere (Chrome/Firefox desktop) hls.js — lazy-loaded
// into its own chunk only when native HLS is missing — drives the element
// through MSE (@maktaba/tvplayer attachVod, the same loading the live player
// uses). Direct-play sessions set direct_url straight on the element.
//
// Signed URLs: manifest_url carries ?sig= and every child URI the streaming
// service serves carries it too. When the token expires mid-video (HTTP
// 401/403 under hls.js; under native HLS a media error or stall past
// expires_at, or a manifest probe answering 401/403) the session is reopened
// for a fresh signed URL and playback resumes at the current position.
// Playback failures after the session opened (lib/playbackReport) are posted
// to POST /api/stream/sessions/{id}/errors, which logs them as
// `playback_failed`: the element's error on a direct file, hls.js / native
// HLS failures that end in a reopen or the error screen, and a stream that
// stops making progress while it should be playing (STALL_REPORT_MS).
// The rich control surface (speed, PiP, keyboard map, chapter ticks,
// caption sizing, resume, scrub thumbnails: story 45.19) works on top of the
// <video> either way.
// What went wrong (the session would not open, or playback failed for good)
// shows as one error state: "This video can't play right now", the sentence
// of its kind (lib/errorKind) and that kind's actions, with the status and
// the problem's type, title and detail under a Details disclosure only — the
// server's words (which can name files on the home's disk) never in the
// message itself.
// Epic 58 story 58.06: in Chrome on the home's HTTPS address, Cast sends the video (or the
// server queue it plays) to a TV through Maktaba's receiver (components/CastControl).
// Epic 45 Phase 2: at the end, Up next (components/UpNext) offers the play
// queue's next video or the series' next lesson, and starts it after 10 s.
import { useHomeStatus } from "../lib/homeStatus";
import { useCallback, useEffect, useRef, useState } from "react";
import { useParams, useSearchParams, useLocation, useNavigate } from "react-router-dom";
import { Button } from "@ds/components/Button/Button";
import { ErrorState } from "@ds/components/ErrorState/ErrorState";
import {
  api,
  ApiError,
  PROBLEM_INSUFFICIENT_STORAGE,
  PROBLEM_TRANSCODE_BUSY,
  TRANSCODE_BUSY_RETRY_MS,
  PROBLEM_VIDEO_UNAVAILABLE_OFFLINE,
} from "../lib/api";
import {
  classifyError,
  classifyPlayback,
  errorStateKind,
  type ClassifiedError,
  type PlaybackFault,
} from "../lib/errorKind";
import { useI18n } from "../lib/i18n";
import { actionRequestId, withRequestId } from "../lib/requestIds";
import { attachVod, carrySig } from "@maktaba/tvplayer";
import { mediaError, reportPlaybackFailure, type PlaybackFailure } from "../lib/playbackReport";
import { UpNext } from "../components/UpNext";
import { ScrubPreview } from "../components/ScrubPreview";
import { BackButton } from "../components/BackButton";
import { formatDuration } from "../components/VideoViews";
import { useMyParental, useMyTime } from "../lib/parental";
import { timeRefusal, type TimeRefusal } from "../lib/parentalApi";
import { TimeLeft, TimesUp, TimeWarning } from "../components/parental/TimeState";
import { BlockedOr } from "../components/parental/AskParent";
import {
  attachLauncher,
  launcherPlays,
  launcherSessionFields,
} from "../bigscreen/input/launcherMedia";
import { CastControl } from "../components/CastControl";
import {
  SUBTITLE_FONTS,
  markedTrack,
  marksAllowed,
  subtitleClass,
  useSubtitleFont,
  type SubtitleFont,
} from "../lib/subtitleFont";

interface OpenSessionResponse {
  session_id: string;
  mode: string;
  manifest_url?: string;
  direct_url?: string;
  expires_at: string;
  /** The video's length in the catalogue (absent when unknown). */
  duration_sec?: number;
  /**
   * The id of the request that opened the session (this app's, story 53.08): the playlist's
   * URL carries it as `rid`, so the home's lines for the playback share one id.
   */
  rid?: string;
  /**
   * Where in the video the stream starts (absent: its start): a transcode
   * opened at a position. Its times are the video's; before it, nothing plays.
   */
  start_sec?: number;
  /** Sidecar subtitle tracks, when the server lists them. */
  subtitles?: SubtitleTrack[];
  /** This home puts the Quran's subtitle cues in a <c.quran> span (absent: an older home). */
  quran_marked?: boolean;
}
interface SubtitleTrack {
  lang: string;
  label?: string;
  url: string;
}
interface Chapter {
  id: number;
  start_sec: number;
  title: string;
}

/** Why the video cannot play: its kind, and a more precise sentence when the app has one. */
interface Failure {
  error: ClassifiedError;
  /** i18n key of a sentence that says more than the kind's (a full disk). */
  sentence?: string;
  /** another video is being converted on the home: the player waits and asks again */
  waiting?: boolean;
}

const SPEEDS = [0.5, 0.75, 1, 1.25, 1.5, 2];
const CAPTION_SCALES = [0.75, 1, 1.25, 1.5];
/** Treat a signed URL as expired this long before expires_at. */
const EXPIRY_SKEW_MS = 30_000;
/** How long after `g` the next key belongs to the global `g …` leader. */
const LEADER_MS = 1200;

// Letter shortcuts match the physical key (e.code), so Caps Lock, Shift and
// a non-Latin layout (Arabic) still work.
function shortcutKey(e: React.KeyboardEvent): string {
  if (/^Key[A-Z]$/.test(e.code)) return e.code.slice(3).toLowerCase();
  return e.key.length === 1 ? e.key.toLowerCase() : e.key;
}

// Keys typed into a control (the speed select, a button) are that control's.
function isControlTarget(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false;
  return Boolean(el.closest("input, select, textarea, button, a, [contenteditable='true']"));
}

/** Reopens of a stream gone within GONE_WINDOW_MS before the error screen. */
const GONE_REOPENS = 3;
const GONE_WINDOW_MS = 2 * 60_000;

/** Playing but no progress this long: the stall is reported (once per stream). */
export const STALL_REPORT_MS = 15_000;

/** At the video's end: within 2% of its length, 5 s at least. */
export function nearEnd(position: number, duration: number): boolean {
  if (!Number.isFinite(duration) || duration <= 0) return false;
  return position >= duration - Math.max(5, duration * 0.02);
}

export interface VideoPlayerProps {
  /**
   * Times (seconds) marked on the progress bar, like the chapter ticks —
   * the search matches page marks every match.
   */
  markers?: number[];
  /** The <video> element once it is on the page (null when it goes), so a parent can seek it. */
  onVideoElement?: (el: HTMLVideoElement | null) => void;
  /** Leaves out the Back button (a parent page has its own). */
  hideBack?: boolean;
  /** Starts playing as soon as the stream is attached (the viewer already pressed Play). */
  autoPlay?: boolean;
  /**
   * Epic 46 (big screen): the stream and its reports only — no desk bar, no
   * native controls, no desk key map; the caller draws its own controls over
   * the element (onVideoElement) and sets the subtitle size
   * (--mkt-caption-scale) on an ancestor.
   */
  bare?: boolean;
  /** The subtitle font a caller with its own controls (bare) picked; this page's own otherwise. */
  subtitleFont?: SubtitleFont;
  /** Told whether this session can use the font with vowel marks. */
  onMarksAllowed?: (allowed: boolean) => void;
}

export function VideoPlayer({
  markers,
  onVideoElement,
  hideBack = false,
  autoPlay = false,
  bare = false,
  subtitleFont,
  onMarksAllowed,
}: VideoPlayerProps = {}) {
  const { videoId } = useParams();
  const [params] = useSearchParams();
  const location = useLocation();
  const { t } = useI18n();
  const nav = useNavigate();
  const [session, setSession] = useState<OpenSessionResponse | null>(null);
  const [err, setErr] = useState<Failure | null>(null);
  const [playError, setPlayError] = useState<Failure | null>(null);
  // Epic 57 story 57.15: the home said this account's time is over (403
  // parental-time). Playback has stopped, with where it stopped; nothing asks the
  // home again until the viewer does.
  const [timeUp, setTimeUp] = useState<(TimeRefusal & { at: number }) | null>(null);
  // The last playback failure heard of: what the error screen says when the
  // stream cannot be recovered.
  const faultRef = useRef<PlaybackFault | null>(null);
  const [reload, setReload] = useState(0);
  const leaderUntil = useRef(0);
  const [chapters, setChapters] = useState<Chapter[]>([]);
  const [duration, setDuration] = useState(0);
  const [speed, setSpeed] = useState(1);
  const [captionScale, setCaptionScale] = useState(1);
  const [ownFont, setOwnFont] = useSubtitleFont();
  useEffect(() => {
    onMarksAllowed?.(session !== null && marksAllowed(session));
  }, [session, onMarksAllowed]);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  // the element as state too: Up next listens to it
  const [videoEl, setVideoElState] = useState<HTMLVideoElement | null>(null);
  const onVideoElementRef = useRef(onVideoElement);
  onVideoElementRef.current = onVideoElement;
  const setVideoEl = useCallback((el: HTMLVideoElement | null) => {
    videoRef.current = el;
    setVideoElState(el);
    onVideoElementRef.current?.(el);
  }, []);
  // Up next (and Play all) open the next video already playing
  const autoplay = autoPlay || (location.state as { autoplay?: boolean } | null)?.autoplay === true;
  const sessionIdRef = useRef<string | null>(null);
  // Where the next attachment starts: the ?t= deep link first, then the
  // position playback had reached when a signed URL had to be refreshed.
  const resumeRef = useRef<{ at: number; play: boolean } | null>(null);
  const refreshingRef = useRef(false);
  // When the stream went away and was opened again: past GONE_REOPENS within
  // GONE_WINDOW_MS, the error screen instead of a reopen loop.
  const goneRef = useRef<number[]>([]);
  // A stream attached at a position, not yet playing: the element's time is
  // not the viewer's yet, so no progress is posted (it would move the resume
  // point back).
  const startingRef = useRef(false);
  // Epic 58: the Samsung or LG launcher's player failed this stream; the session was opened
  // again as a transcode from here (once a video: a second failure is the error screen).
  const forcedRef = useRef<{ videoId: string; at: number } | null>(null);

  // Posts a playback failure of the stream now attached to the server's log.
  const report = useCallback(
    (s: OpenSessionResponse, f: PlaybackFailure) => {
      // a stall ends nothing; the reopen limit's cause is the failure before it
      if (f.outcome !== "stalled" && f.code !== "reopen_limit") faultRef.current = f;
      if (!videoId) return;
      reportPlaybackFailure(
        {
          sessionId: s.session_id,
          videoId,
          mode: s.mode,
          positionSec: videoRef.current?.currentTime ?? 0,
        },
        f
      );
    },
    [videoId]
  );

  const tParam = Number(params.get("t"));
  const startAt = Number.isFinite(tParam) && tParam > 0 ? tParam : 0;

  const failure = useCallback(
    (e: unknown): Failure => ({
      error: classifyError(e),
      ...(e instanceof ApiError && e.problem.type === PROBLEM_VIDEO_UNAVAILABLE_OFFLINE
        ? { sentence: "homeOffline.video" }
        : e instanceof ApiError && e.problem.type === PROBLEM_INSUFFICIENT_STORAGE
          ? { sentence: "player.diskFull" }
          : e instanceof ApiError && e.problem.type === PROBLEM_TRANSCODE_BUSY
            ? { sentence: "stream.wait_transcode", waiting: true }
            : {}),
    }),
    []
  );
  // The stream could not be recovered: why, from the last failure heard of.
  const playFailed = useCallback(() => {
    setPlayError({ error: classifyPlayback(faultRef.current) });
  }, []);

  // Epic 57 story 57.15: stop for the account's time. The stream is closed and the
  // time's-up screen takes the player's place; the home is not asked again here.
  const stopForTime = useCallback((over: TimeRefusal, position?: number) => {
    const el = videoRef.current;
    const at = position ?? el?.currentTime ?? 0;
    el?.pause?.();
    const id = sessionIdRef.current;
    if (id) {
      sessionIdRef.current = null;
      void api.delete(`/api/stream/sessions/${encodeURIComponent(id)}`).catch(() => {});
    }
    setSession(null);
    setTimeUp({ ...over, at: Number.isFinite(at) ? at : 0 });
  }, []);
  // The home's own answer about this account's time (a restricted account only),
  // for the countdown and the warnings. When it says the time is over, stop.
  const { restricted } = useMyParental();
  // A time rule may cover one library only, and the home counts such a rule only
  // when it is told the library: the video's own (GET /api/videos/{id}), read for a
  // restricted account alone. undefined: not read yet (the home is not asked about
  // the time before it is); null: it could not be read, so the home is asked about
  // the whole account, and still refuses the stream itself.
  const [libraryId, setLibraryId] = useState<string | null | undefined>(undefined);
  useEffect(() => {
    setLibraryId(undefined);
    if (!restricted || !videoId) return;
    let alive = true;
    api
      .get<{ library_id?: string | null } | null>(`/api/videos/${encodeURIComponent(videoId)}`)
      .then((v) => {
        if (alive) setLibraryId(typeof v?.library_id === "string" ? v.library_id || null : null);
      })
      .catch(() => {
        if (alive) setLibraryId(null);
      });
    return () => {
      alive = false;
    };
  }, [restricted, videoId]);
  const { time } = useMyTime(
    restricted && !timeUp && libraryId !== undefined,
    libraryId ?? undefined
  );
  useEffect(() => {
    if (time && !time.allowed && sessionIdRef.current)
      stopForTime({ reason: time.reason, nextAllowedAt: time.nextAllowedAt });
  }, [time, stopForTime]);

  // Open a streaming session for this video.
  useEffect(() => {
    if (!videoId) return;
    let cancelled = false;
    // A new video (or a retry) starts clean: no old error, no old stream.
    setErr(null);
    setPlayError(null);
    setTimeUp(null);
    faultRef.current = null;
    setSession(null);
    // the open call's own id (the same action's): its playlist carries it as rid
    const rid = actionRequestId();
    const forced = forcedRef.current?.videoId === videoId ? forcedRef.current : null;
    if (!forced) forcedRef.current = null;
    const from = forced ? forced.at : startAt;
    api
      .post<OpenSessionResponse>("/api/stream/sessions", {
        video_id: videoId,
        // a transcode starts there (?t=, the resume point)
        ...(from > 0 ? { start_sec: Math.floor(from) } : {}),
        // in a TV launcher: which TV, and what it decodes (Epic 58)
        ...launcherSessionFields(),
        ...(forced ? { force_transcode: true } : {}),
      })
      .then((s) => {
        if (cancelled) {
          // Left before the answer came: close the session it opened.
          if (s?.session_id) {
            void api
              .delete(`/api/stream/sessions/${encodeURIComponent(s.session_id)}`)
              .catch(() => {});
          }
          return;
        }
        if (!s?.session_id || !(s.manifest_url || s.direct_url)) {
          // Nothing to play: say so instead of showing a dead player.
          if (s?.session_id) {
            void api
              .delete(`/api/stream/sessions/${encodeURIComponent(s.session_id)}`)
              .catch(() => {});
          }
          setErr({ error: classifyError(null) });
          return;
        }
        sessionIdRef.current = s.session_id;
        setSession({ ...s, rid });
      })
      .catch((e) => {
        if (cancelled) return;
        const over = timeRefusal(e);
        if (over) setTimeUp({ ...over, at: startAt });
        else setErr(failure(e));
      });
    return () => {
      cancelled = true;
      const id = sessionIdRef.current;
      if (id) {
        sessionIdRef.current = null;
        void api.delete(`/api/stream/sessions/${encodeURIComponent(id)}`).catch(() => {});
      }
    };
  }, [videoId, startAt, failure, reload]);

  // Epic 59 story 59.05: the home's transcodes are all taken (a Light home converts one at a
  // time in software): ask again until this one starts.
  const waiting = err?.waiting === true;
  useEffect(() => {
    if (!waiting) return;
    const id = window.setTimeout(() => setReload((x) => x + 1), TRANSCODE_BUSY_RETRY_MS);
    return () => window.clearTimeout(id);
  }, [waiting, err]);

  // Chapter ticks for the scrubber.
  useEffect(() => {
    if (!videoId) return;
    api
      .get<{ items: Chapter[] }>(`/api/videos/${encodeURIComponent(videoId)}/chapters`)
      .then((r) =>
        setChapters(
          (Array.isArray(r?.items) ? r.items : []).filter(
            (c): c is Chapter => c != null && typeof c.start_sec === "number"
          )
        )
      )
      .catch(() => setChapters([]));
  }, [videoId]);

  // Watch-progress reporting (server debounces to ≤1 write/s/session).
  useEffect(() => {
    const el = videoRef.current;
    if (!el || !session) return;
    let last = 0;
    const beat = (completed = false) => {
      if (startingRef.current) return;
      void api
        .post(`/api/stream/sessions/${encodeURIComponent(session.session_id)}/progress`, {
          position_sec: Math.floor(el.currentTime),
          ...(completed ? { completed: true } : {}),
        })
        .catch((e: unknown) => {
          // the home counted this account's time out: stop here, and say so
          const over = timeRefusal(e);
          if (over) stopForTime(over);
        });
    };
    // While it plays the home hears of it every 5 s, well inside the 60 s a
    // restricted account's stream is served for after its last post (story 57.14).
    const onTimeUpdate = () => {
      const now = Date.now();
      if (now - last < 5000) return;
      last = now;
      beat();
    };
    const onPause = () => beat();
    // Playing again after a pause longer than that: the post opens the stream again.
    const onPlay = () => {
      last = Date.now();
      beat();
    };
    // Completed only at the video's real end (the catalogue's length): a stream
    // that stopped short of it ends early. With no length known at all, the end
    // of playback is all there is to go by.
    const onEnded = () => {
      const length = session.duration_sec || el.duration;
      beat(!(length > 0) || nearEnd(el.currentTime, length));
    };
    const onLoaded = () => {
      setDuration(el.duration || 0);
    };
    el.addEventListener("timeupdate", onTimeUpdate);
    el.addEventListener("pause", onPause);
    el.addEventListener("play", onPlay);
    el.addEventListener("ended", onEnded);
    el.addEventListener("loadedmetadata", onLoaded);
    return () => {
      el.removeEventListener("timeupdate", onTimeUpdate);
      el.removeEventListener("pause", onPause);
      el.removeEventListener("play", onPlay);
      el.removeEventListener("ended", onEnded);
      el.removeEventListener("loadedmetadata", onLoaded);
    };
  }, [session, stopForTime]);

  // Attach the stream. Direct play: the file URL on the element. HLS: native
  // or hls.js (attachVod), starting at the ?t= offset or the resume point.
  useEffect(() => {
    const el = videoRef.current;
    if (!el || !session || !videoId) return;
    const resume = resumeRef.current;
    resumeRef.current = null;
    const at = resume ? resume.at : startAt;
    el.playbackRate = speed;
    startingRef.current = at > 0;
    const onPlaying = () => {
      startingRef.current = false;
    };
    el.addEventListener("playing", onPlaying);
    const resumePlay = () => {
      if (resume?.play) void el.play?.()?.catch?.(() => {});
    };
    // A start past the end (?t=99999) lands just before the end instead: the
    // video's end (a transcode's playlist ends where it has got to).
    const clampStart = () => {
      const d = session.duration_sec || el.duration;
      if (Number.isFinite(d) && d > 0 && el.currentTime > d - 1)
        el.currentTime = Math.max(0, d - 1);
    };
    // Epic 58: in a Samsung or LG launcher, the TV's own player plays it (AVPlay, webOS's
    // <video>) under the page, and this element stands in for it (launcherMedia.ts). A
    // failure opens the stream again once as a transcode, from where it stopped.
    if (launcherPlays()) {
      const direct = session.direct_url || !session.manifest_url;
      const url = direct
        ? session.direct_url || ""
        : withRequestId(session.manifest_url || "", session.rid);
      const h = attachLauncher(
        el,
        {
          url,
          startAt: at,
          subtitles: (session.subtitles ?? []).map((s) => ({
            ...s,
            url: carrySig(
              marksAllowed(session) ? markedTrack(s.url) : s.url,
              session.manifest_url || session.direct_url || ""
            ),
          })),
        },
        (error) => {
          const position = el.currentTime;
          const again = forcedRef.current?.videoId === videoId;
          report(session, {
            engine: direct ? "direct" : "native",
            outcome: again ? "fatal" : "reopen",
            code: "launcher_player",
            message: error,
            url,
          });
          if (again) {
            playFailed();
            return;
          }
          forcedRef.current = { videoId, at: position };
          resumeRef.current = { at: position, play: true };
          setReload((x) => x + 1);
        }
      );
      el.addEventListener("loadedmetadata", clampStart, { once: true });
      return () => {
        el.removeEventListener("loadedmetadata", clampStart);
        el.removeEventListener("playing", onPlaying);
        h.detach();
      };
    }
    // direct_url: the file itself (the API keeps it in manifest_url too, for the apps)
    if (session.direct_url || !session.manifest_url) {
      const onMeta = () => {
        if (at > 0) el.currentTime = at;
        clampStart();
        resumePlay();
      };
      const onError = () => {
        report(session, {
          engine: "direct",
          outcome: "fatal",
          ...mediaError(el),
          url: el.currentSrc || session.direct_url,
        });
        playFailed();
      };
      el.addEventListener("loadedmetadata", onMeta, { once: true });
      el.addEventListener("error", onError);
      el.src = session.direct_url || "";
      return () => {
        el.removeEventListener("loadedmetadata", onMeta);
        el.removeEventListener("error", onError);
        el.removeEventListener("playing", onPlaying);
      };
    }
    let cancelled = false;
    // Expired signed URL: reopen the session (the server hands back the same
    // session with a freshly signed URL) and re-attach where we were. A stream
    // gone (its transcode stopped short, its session cleaned up) the same way:
    // the server opens a new one.
    const refresh = (position: number, wasPlaying: boolean) => {
      if (refreshingRef.current) return;
      refreshingRef.current = true;
      const rid = actionRequestId();
      api
        .post<OpenSessionResponse>("/api/stream/sessions", {
          video_id: videoId,
          start_sec: Math.floor(position),
          ...launcherSessionFields(),
          ...(forcedRef.current?.videoId === videoId ? { force_transcode: true } : {}),
        })
        .then((s) => {
          if (cancelled) {
            // Unmounted / navigated away while reopening: close what we got.
            void api
              .delete(`/api/stream/sessions/${encodeURIComponent(s.session_id)}`)
              .catch(() => {});
            return;
          }
          const prev = sessionIdRef.current;
          if (prev && prev !== s.session_id) {
            void api.delete(`/api/stream/sessions/${encodeURIComponent(prev)}`).catch(() => {});
          }
          sessionIdRef.current = s.session_id;
          resumeRef.current = { at: position, play: wasPlaying };
          setSession({ ...s, rid });
        })
        .catch((e) => {
          if (cancelled) return;
          const over = timeRefusal(e);
          if (over) stopForTime(over, position);
          else setErr(failure(e));
        })
        .finally(() => {
          refreshingRef.current = false;
        });
    };
    const gone = (position: number, wasPlaying: boolean) => {
      const now = Date.now();
      const recent = goneRef.current.filter((t) => now - t < GONE_WINDOW_MS);
      if (recent.length >= GONE_REOPENS) {
        if (!cancelled) {
          report(session, {
            engine: h.mode === "native" ? "native" : "hls.js",
            outcome: "fatal",
            code: "reopen_limit",
            message: `stream gone ${recent.length + 1} times in ${GONE_WINDOW_MS / 1000}s`,
          });
          playFailed();
        }
        return;
      }
      goneRef.current = [...recent, now];
      refresh(position, wasPlaying);
    };
    const expiresAt = Date.parse(session.expires_at);
    const h = attachVod(el, withRequestId(session.manifest_url, session.rid), {
      startAt: at,
      onAuthError: refresh,
      onGone: gone,
      onFatal: () => {
        if (!cancelled) playFailed();
      },
      onError: (e) => {
        if (!cancelled) report(session, e);
      },
      isExpired: () => Number.isFinite(expiresAt) && Date.now() >= expiresAt - EXPIRY_SKEW_MS,
    });
    el.addEventListener("loadedmetadata", clampStart, { once: true });
    el.addEventListener("loadedmetadata", resumePlay, { once: true });
    // A transcode opened at a position starts there: a seek before it opens the
    // video again at the seek's position.
    const streamStart = session.start_sec ?? 0;
    const onSeeking = () => {
      if (streamStart > 0 && el.currentTime < streamStart - 1) refresh(el.currentTime, !el.paused);
    };
    el.addEventListener("seeking", onSeeking);
    return () => {
      cancelled = true;
      el.removeEventListener("loadedmetadata", clampStart);
      el.removeEventListener("loadedmetadata", resumePlay);
      el.removeEventListener("playing", onPlaying);
      el.removeEventListener("seeking", onSeeking);
      h.detach();
    };
    // speed is applied on attach only; the controls set it live.
  }, [session, videoId, startAt, failure, report, playFailed, stopForTime]);

  // A stream that stops arriving while it should play (a direct file whose
  // reads stall on the NAS, segments that never come) raises no error of its
  // own: past STALL_REPORT_MS without progress it is reported, once a stream.
  useEffect(() => {
    const el = videoRef.current;
    if (!el || !session) return;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let reported = false;
    const clear = () => {
      if (timer) clearTimeout(timer);
      timer = null;
    };
    const arm = () => {
      clear();
      if (reported || el.paused || el.ended) return;
      const at = el.currentTime;
      timer = setTimeout(() => {
        timer = null;
        if (reported || el.paused || el.ended || el.currentTime !== at) return;
        reported = true;
        report(session, {
          engine: session.direct_url || !session.manifest_url ? "direct" : "hls.js",
          outcome: "stalled",
          code: "stalled",
          message: `no progress for ${STALL_REPORT_MS / 1000}s (readyState ${el.readyState}, networkState ${el.networkState})`,
          url: session.direct_url || session.manifest_url,
        });
      }, STALL_REPORT_MS);
    };
    // progress re-arms the timer; a pause or the end stops it
    const onProgress = () => arm();
    el.addEventListener("play", arm);
    el.addEventListener("waiting", arm);
    el.addEventListener("timeupdate", onProgress);
    el.addEventListener("pause", clear);
    el.addEventListener("ended", clear);
    return () => {
      clear();
      el.removeEventListener("play", arm);
      el.removeEventListener("waiting", arm);
      el.removeEventListener("timeupdate", onProgress);
      el.removeEventListener("pause", clear);
      el.removeEventListener("ended", clear);
    };
  }, [session, report]);

  // Watch analytics (Epic 44 story 44.3): the server records the play from the
  // stream session's progress posts above and its close, with the app from
  // X-Maktaba-Client; the player no longer calls /api/watch/* (one record per
  // play, not two).

  const changeSpeed = useCallback((dir: number) => {
    setSpeed((cur) => {
      const idx = SPEEDS.indexOf(cur);
      const next = SPEEDS[Math.min(SPEEDS.length - 1, Math.max(0, idx + dir))];
      if (videoRef.current) videoRef.current.playbackRate = next;
      return next;
    });
  }, []);

  // Keyboard map: Space/K play-pause, J/L ∓10s, ←/→ ∓5s, M mute,
  // ,/. frame-ish step, 0-9 seek %, F fullscreen, C captions, +/- speed.
  const onKeyDown = useCallback(
    (e: React.KeyboardEvent) => {
      const el = videoRef.current;
      if (!el) return;
      // Leave browser shortcuts (Ctrl/Cmd+F, Cmd+C) and keys typed into a
      // control alone.
      if (e.ctrlKey || e.metaKey || e.altKey || isControlTarget(e.target)) return;
      const k = shortcutKey(e);
      // `g` starts the global `g …` leader: the next key is the app's.
      if (Date.now() < leaderUntil.current) {
        leaderUntil.current = 0;
        return;
      }
      if (k === "g") {
        leaderUntil.current = Date.now() + LEADER_MS;
        return;
      }
      if (k === " " || k === "k") {
        e.preventDefault();
        if (el.paused) void el.play();
        else el.pause();
      } else if (k === "j") el.currentTime -= 10;
      else if (k === "l") el.currentTime += 10;
      else if (k === "ArrowLeft") el.currentTime -= 5;
      else if (k === "ArrowRight") el.currentTime += 5;
      else if (k === "m") el.muted = !el.muted;
      else if (k === ",") el.currentTime -= 1 / 30;
      else if (k === ".") el.currentTime += 1 / 30;
      else if (/^[0-9]$/.test(k) && el.duration) el.currentTime = (Number(k) / 10) * el.duration;
      else if (k === "f") {
        if (document.fullscreenElement) void document.exitFullscreen();
        else void el.requestFullscreen?.();
      } else if (k === "c") {
        const tr = el.textTracks?.[0];
        if (tr) tr.mode = tr.mode === "showing" ? "hidden" : "showing";
      } else if (k === "+" || k === "=") changeSpeed(1);
      else if (k === "-") changeSpeed(-1);
    },
    [changeSpeed]
  );

  async function togglePip() {
    const el = videoRef.current as
      (HTMLVideoElement & { requestPictureInPicture?: () => Promise<unknown> }) | null;
    if (!el) return;
    try {
      if (document.pictureInPictureElement) await document.exitPictureInPicture();
      else await el.requestPictureInPicture?.();
    } catch {
      /* PiP unsupported / blocked — non-fatal */
    }
  }

  // a pasted link (no in-app history) goes back to the video's page
  const backButton =
    hideBack || bare ? null : <BackButton fallback={videoId ? `/videos/${videoId}` : "/library"} />;

  const homeStatus = useHomeStatus(false);
  const streamingDown = ["down", "restarting", "degraded"].includes(
    homeStatus?.components.streaming ?? "ok"
  );

  // The error state: the kind's sentence and actions; the server's own words
  // only under Details.
  const failedView = ({ error: e, sentence }: Failure) => {
    const retry = e.kind !== "notFound" && e.kind !== "noAccess" && e.kind !== "signedOut";
    const facts: [string, string][] = [
      ["player.error.status", e.status > 0 ? String(e.status) : ""],
      ["player.error.type", e.slug],
      ["player.error.problem", e.title],
      ["player.error.detail", e.detail],
    ];
    const shown = facts.filter(([, v]) => v !== "");
    return (
      <div className="mkt-player__failed" data-error-kind={e.kind}>
        <ErrorState
          kind={errorStateKind(e.kind)}
          icon={<ErrorIcon />}
          title={t("player.error.title")}
          description={t(
            // Epic 53 story 53.06: streaming is down on the home (its /status.json says
            // so): that, instead of a generic error
            streamingDown &&
              e.kind !== "notFound" &&
              e.kind !== "noAccess" &&
              e.kind !== "signedOut"
              ? "status.player"
              : (sentence ?? `player.error.${e.kind}`)
          )}
          action={
            <>
              {e.kind === "signedOut" && (
                <Button
                  onClick={() =>
                    nav("/login", { state: { from: location.pathname + location.search } })
                  }
                >
                  {t("player.error.signIn")}
                </Button>
              )}
              {retry && (
                <Button onClick={() => setReload((x) => x + 1)}>{t("common.retry")}</Button>
              )}
              {backButton}
            </>
          }
        />
        {shown.length > 0 && (
          <details className="mkt-player__details">
            <summary>{t("player.error.details")}</summary>
            <dl>
              {shown.map(([k, v]) => (
                <div key={k}>
                  <dt>{t(k)}</dt>
                  <dd>
                    <bdi>{v}</bdi>
                  </dd>
                </div>
              ))}
            </dl>
          </details>
        )}
      </div>
    );
  };

  if (timeUp)
    return (
      <div className="mkt-player__failed" data-error-kind="parentalTime">
        <TimesUp
          reason={timeUp.reason}
          nextAllowedAt={timeUp.nextAllowedAt}
          savedAt={timeUp.at >= 1 ? formatDuration(timeUp.at) : undefined}
          // the viewer's own tap (a parent may have given more time since)
          onCheck={() => {
            if (timeUp.at > 0) resumeRef.current = { at: timeUp.at, play: true };
            setReload((x) => x + 1);
          }}
          action={backButton}
        />
      </div>
    );
  if (err?.waiting)
    return (
      <div className="mkt-player__loading" role="status" data-testid="player-waiting">
        {backButton}
        <p>{t("stream.wait_transcode")}</p>
      </div>
    );
  // Epic 57: for a limited sign-in a 404 may be the limit: ask a parent
  if (err && err.error.kind === "notFound" && videoId)
    return (
      <BlockedOr
        kind="video"
        id={videoId}
        onCheck={() => setReload((x) => x + 1)}
        action={backButton}
        fallback={failedView(err)}
      />
    );
  if (err) return failedView(err);
  if (!session)
    return (
      <div className="mkt-player__loading">
        {backButton}
        <p className="mkt-loading">{t("common.loading")}</p>
      </div>
    );

  const tracks = session.subtitles ?? [];
  const canMark = marksAllowed(session);
  const sigSource = session.manifest_url || session.direct_url || "";

  return (
    <section
      className="mkt-player"
      onKeyDown={bare ? undefined : onKeyDown}
      tabIndex={bare ? -1 : 0}
      aria-label={t("video.tab.watch")}
    >
      {!bare && (
        <div className="mkt-player__bar">
          {backButton}
          <div className="mkt-player__controls">
            <label className="mkt-field">
              <span className="mkt-field__label">{t("player.speed")}</span>
              <select
                value={speed}
                aria-label={t("player.speed")}
                onChange={(e) => {
                  const v = Number(e.target.value);
                  setSpeed(v);
                  if (videoRef.current) videoRef.current.playbackRate = v;
                }}
              >
                {SPEEDS.map((s) => (
                  <option key={s} value={s}>
                    {s}×
                  </option>
                ))}
              </select>
            </label>
            <label className="mkt-field">
              <span className="mkt-field__label">{t("player.subtitleSize")}</span>
              <select
                value={captionScale}
                aria-label={t("player.subtitleSize")}
                onChange={(e) => setCaptionScale(Number(e.target.value))}
              >
                {CAPTION_SCALES.map((s) => (
                  <option key={s} value={s}>
                    {Math.round(s * 100)}%
                  </option>
                ))}
              </select>
            </label>
            {canMark && (
              <label className="mkt-field">
                <span className="mkt-field__label">{t("player.subtitleFont")}</span>
                <select
                  value={ownFont}
                  aria-label={t("player.subtitleFont")}
                  title={t("player.subtitleFont.hint")}
                  onChange={(e) => setOwnFont(e.target.value as SubtitleFont)}
                >
                  {SUBTITLE_FONTS.map((f) => (
                    <option key={f} value={f}>
                      {t(`player.subtitleFont.${f}`)}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <Button variant="secondary" onClick={togglePip}>
              {t("player.pip")}
            </Button>
            {videoId && <CastControl videoId={videoId} el={videoEl} />}
          </div>
        </div>
      )}
      {playError && <div className="mkt-player__error">{failedView(playError)}</div>}
      <TimeLeft time={time} />
      <TimeWarning time={time} />
      <div
        className="mkt-player__stage"
        style={bare ? undefined : { ["--mkt-caption-scale" as string]: String(captionScale) }}
      >
        <video
          ref={setVideoEl}
          data-testid="mkt-video"
          className={subtitleClass(subtitleFont ?? ownFont, canMark)}
          controls={!bare}
          playsInline
          autoPlay={autoplay}
          preload="metadata"
          // the video's picture until it plays (a missing one leaves the frame)
          poster={videoId ? carrySig(`/api/videos/${videoId}/poster`, sigSource) : undefined}
        >
          {tracks.map((tr) => (
            <track
              key={`${tr.lang}:${tr.url}`}
              kind="subtitles"
              srcLang={tr.lang}
              label={tr.label || tr.lang}
              src={carrySig(canMark ? markedTrack(tr.url) : tr.url, sigSource)}
            />
          ))}
        </video>
        {duration > 0 && chapters.length > 0 && (
          <div className="mkt-player__chapters" aria-hidden="true">
            {chapters.map((c) => (
              <span
                key={c.id}
                className="mkt-player__tick"
                title={c.title}
                style={{
                  insetInlineStart: `${Math.min(100, Math.max(0, (c.start_sec / duration) * 100))}%`,
                }}
              />
            ))}
          </div>
        )}
        {duration > 0 && markers && markers.length > 0 && (
          <div className="mkt-player__marks" aria-hidden="true" data-testid="mkt-player-marks">
            {markers.map((at, i) => (
              <span
                key={`${i}:${at}`}
                className="mkt-player__mark"
                style={{
                  insetInlineStart: `${Math.min(100, Math.max(0, (at / duration) * 100))}%`,
                }}
              />
            ))}
          </div>
        )}
        {videoId && !bare && <ScrubPreview videoId={videoId} el={videoEl} />}
        {videoId && !bare && <UpNext videoId={videoId} el={videoEl} />}
      </div>
    </section>
  );
}

/** The error state's mark: a circled exclamation (nothing in it mirrors in RTL). */
function ErrorIcon() {
  return (
    <svg
      width="40"
      height="40"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
    >
      <circle cx="12" cy="12" r="10" />
      <line x1="12" y1="7" x2="12" y2="13" />
      <circle cx="12" cy="17" r="0.5" fill="currentColor" />
    </svg>
  );
}
