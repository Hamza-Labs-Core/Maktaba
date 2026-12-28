package com.hamzalabs.maktaba.desktop

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.hamzalabs.maktaba.core.api.ApiClient
import com.hamzalabs.maktaba.core.api.ApiException
import com.hamzalabs.maktaba.core.api.Capabilities
import com.hamzalabs.maktaba.core.api.Chapter
import com.hamzalabs.maktaba.core.api.ErrorKind
import com.hamzalabs.maktaba.core.api.Failure
import com.hamzalabs.maktaba.core.api.Feature
import com.hamzalabs.maktaba.core.api.ProgressAnswer
import com.hamzalabs.maktaba.core.api.TimeReason
import com.hamzalabs.maktaba.core.api.Rendition as Rung
import com.hamzalabs.maktaba.core.api.busyRetryMs
import com.hamzalabs.maktaba.core.api.chapters
import com.hamzalabs.maktaba.core.api.streamCapabilities
import com.hamzalabs.maktaba.core.api.myVideo
import com.hamzalabs.maktaba.core.api.videoDetail
import com.hamzalabs.maktaba.core.playback.PlaybackValues
import com.hamzalabs.maktaba.core.playback.QualityOption
import com.hamzalabs.maktaba.core.playback.TrackChoice
import com.hamzalabs.maktaba.core.playback.nextVideo
import com.hamzalabs.maktaba.core.playback.pickTrack
import com.hamzalabs.maktaba.core.playback.plan
import com.hamzalabs.maktaba.core.playback.sameLanguage
import com.hamzalabs.maktaba.core.api.VideoSubtitle
import com.hamzalabs.maktaba.core.api.videoSubtitles
import com.hamzalabs.maktaba.core.playback.SubtitleColour
import com.hamzalabs.maktaba.core.playback.SubtitleFont
import com.hamzalabs.maktaba.desktop.watch.Cue
import com.hamzalabs.maktaba.desktop.watch.FileSubtitle
import com.hamzalabs.maktaba.desktop.watch.SubtitleOption
import com.hamzalabs.maktaba.desktop.watch.SubtitleStyle
import com.hamzalabs.maktaba.desktop.watch.directSubtitles
import com.hamzalabs.maktaba.desktop.watch.showing
import com.hamzalabs.maktaba.desktop.watch.ParentalTime
import com.hamzalabs.maktaba.desktop.watch.TimeUp
import com.hamzalabs.maktaba.desktop.watch.Rendition
import com.hamzalabs.maktaba.desktop.watch.UpNextState
import javafx.application.Platform
import javafx.scene.media.AudioTrack
import javafx.scene.media.Media
import javafx.scene.media.MediaPlayer
import javafx.util.Duration
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/** A lease that lapses again this soon after it was reopened for a lapse stops the video. */
const val LAPSE_REOPEN_ONCE_MS = 30_000L

/** What this player can play: the streaming service's profile for JavaFX (H.264, AAC; MP4 or HLS). */
const val STREAM_PROFILE = "desktop-player"

/**
 * A video to play (story 55.01): [startSec] null is where the person left it (story 55.08 reads
 * it), 0 the start. [then] are the videos after it (a playlist's), which Up next offers in turn.
 */
data class PlayRequest(
    val videoId: String,
    val title: String,
    val durationSec: Double? = null,
    val startSec: Int? = null,
    val then: List<PlayRequest> = emptyList(),
    /** The video's library when the page that plays it knows it (null: the Player asks the home). */
    val libraryId: String? = null,
)

/** Where a video resumes (story 55.08): the saved position, unless it was finished or is over 95% in, then 0. */
object ResumePosition {
    fun of(positionSec: Double, completed: Boolean, durationSec: Double?): Int {
        if (completed || positionSec <= 0) return 0
        if (durationSec != null && durationSec > 0 && positionSec / durationSec > 0.95) return 0
        return positionSec.toInt()
    }
}

/** An audio track the Audio menu offers: an HLS rendition (by its NAME) or a direct file's track (by its index). */
data class AudioOption(val name: String?, val language: String?, val rendition: String? = null, val index: Int = 0)

/**
 * The player a video plays in: libmpv's (`mpv.MpvVideo`, story 13.18), JavaFX's ([FxVideo]), or
 * a test's. Each call returns at once.
 */
interface Video {
    fun toggle()
    fun pause()
    fun seek(ms: Long)
    fun sound(volume: Float, muted: Boolean)
    fun dispose()

    /** A direct file's audio track [index] played in place; false: this player cannot (the stream is reopened). */
    fun selectAudio(index: Int): Boolean = false

    /** The caption to draw over the picture, for a player that draws it itself (libmpv's), at [scale] in [colour]; [marks]: in the font that adds vowel marks. */
    fun caption(text: String?, rtl: Boolean, scale: Float, colour: SubtitleColour = SubtitleColour.White, marks: Boolean = false) {}

    /**
     * Subtitles drawn by the player itself (story 13.20): a file's own track or a home's file
     * ([SubtitleOption.Kind.File], [SubtitleOption.Kind.Home]), or none (null: a forced track of
     * the file's may still show). False: this player cannot, and an HLS rendition's cues
     * ([SubtitleOption.Kind.Stream]) are drawn as [caption]s, with nothing of the player's own.
     */
    fun selectSubtitle(option: SubtitleOption?): Boolean = false

    /** Its picture has started: a failure after it is not the file's (true when the player cannot tell). */
    val started: Boolean get() = true

    /** Plays on after [pause] (a channel's Play; story 13.22). */
    fun play() {}

    /**
     * Plays [url] in this same player, from its start (a live stream's live edge), the picture
     * on screen held until the new one's first frame (story 13.22: a channel changed, Back to
     * live); false: this player cannot, and a new one is opened.
     */
    fun load(url: String): Boolean = false
}

/** What a [Video] tells its [Playback], from any thread. */
interface VideoEvents {
    val volume: Float
    val muted: Boolean
    /** A direct file's audio track to play (in [ready]'s order), for a player that switches in place. */
    val audioIndex: Int get() = 0
    /** The subtitles to draw when the file opens (a reopen keeps them; story 13.20), for a player that draws its own. */
    val subtitleChoice: SubtitleOption? get() = null
    /** The size and colour of subtitles without their own styling, taken when the video opened. */
    val subtitleStyle: SubtitleStyle get() = SubtitleStyle()
    /** Ready: its length (null: not known) and, for a file, its audio tracks in order. */
    fun ready(durationMs: Long?, audio: List<AudioOption>)
    /** The home has subtitles on; off, not even a forced track of the file's shows. */
    val subtitlesOn: Boolean get() = true
    /** A file's own subtitle tracks, in order, once it is open (a player that reads them: libmpv's). */
    fun subtitleTracks(tracks: List<FileSubtitle>) {}
    /** The player could not draw [option] (a home's file it could not add), and [why]; the choice before it stays on screen. */
    fun subtitleFailed(option: SubtitleOption, why: String) {}
    fun position(ms: Long)
    fun playing(on: Boolean)
    fun failed(why: String)
    fun ended()
}

/** Makes the [Video] for a stream the proxy serves at [url], from [fromMs] (playing at once when [autoplay]). */
fun interface Players {
    suspend fun open(url: String, fromMs: Long, autoplay: Boolean, events: VideoEvents): Video

    /** The streaming service's profile for what these players play. */
    val profile: String get() = STREAM_PROFILE

    /**
     * Makes the [Video] for a live stream (a channel, story 13.22) the proxy serves at [url],
     * playing at once from its live edge; a player that has no live options opens it as any.
     */
    suspend fun openLive(url: String, events: VideoEvents): Video = open(url, 0, true, events)

    /**
     * These players draw subtitles themselves (libmpv's, story 13.20): in direct play the menu
     * offers the home's subtitles and the file's own tracks. False: as before 13.20.
     */
    val drawsSubtitles: Boolean get() = false

    /**
     * What this machine plays, sent with [profile] as `device_caps` (story 13.19; null: no
     * report, as JavaFX's players and libmpv's before its probe has run).
     */
    fun deviceCaps(): kotlinx.serialization.json.JsonObject? = null
}

/** A JavaFX player, driven on its own thread. */
class FxVideo(val media: MediaPlayer) : Video {
    override fun toggle() = Playback.fx { if (media.status == MediaPlayer.Status.PLAYING) media.pause() else media.play() }
    override fun pause() = Playback.fx { media.pause() }
    override fun play() = Playback.fx { media.play() }
    override fun seek(ms: Long) = Playback.fx { media.seek(Duration.millis(ms.coerceAtLeast(0).toDouble())) }
    override fun sound(volume: Float, muted: Boolean) = Playback.fx {
        media.volume = volume.toDouble()
        media.isMute = muted
    }
    override fun dispose() = Playback.fx { media.dispose() }
}

/** JavaFX's players. */
object FxPlayers : Players {
    override suspend fun open(url: String, fromMs: Long, autoplay: Boolean, events: VideoEvents): Video = Playback.onFx {
        val media = Media(url)
        val p = MediaPlayer(media)
        p.setOnReady {
            if (fromMs > 0) p.seek(Duration.millis(fromMs.toDouble()))
            p.volume = events.volume.toDouble()
            p.isMute = events.muted
            if (autoplay) p.play()
            val tracks = media.tracks.filterIsInstance<AudioTrack>()
                .mapIndexed { i, t -> AudioOption(t.name?.takeIf { it.isNotBlank() }, t.language?.takeIf { it.isNotBlank() }, index = i) }
            events.ready(p.totalDuration.toMillis().takeIf { it.isFinite() }?.toLong(), tracks)
        }
        p.currentTimeProperty().addListener { _, _, t -> events.position(t.toMillis().toLong()) }
        p.statusProperty().addListener { _, _, st -> events.playing(st == MediaPlayer.Status.PLAYING) }
        p.setOnError { events.failed(p.error?.message ?: "The video stopped playing.") }
        p.setOnEndOfMedia { events.ended() }
        FxVideo(p)
    }
}

/**
 * What is playing. As the Android player's: opens a stream session, plays it, reports the
 * position every 10 s (so "continue watching" resumes there), reopens before the signed URL
 * ends or when the player fails (not again within 30 s of opening: then it says why), and
 * closes the session when stopped. The video goes through [StreamProxy] (JavaFX sends no
 * header); JavaFX is driven on its own thread.
 *
 * Story 55.08: it resumes where the person left the video; offers the stream's audio and
 * subtitle tracks (the subtitles drawn by the Player, [caption]) and the session's qualities;
 * keeps the person's track choice for the next video; and offers Up next ([upNext]).
 *
 * A track or quality change runs under the video's job, and every wait in [open] and [reload]
 * is checked against the video's generation ([stop] and [play] move it on): a change that
 * ends after its video was closed or replaced disposes what it made and closes its session.
 */
class Playback(
    val client: ApiClient,
    private val scope: CoroutineScope,
    /** Outlives the screen: a stopped video's last position and its session's close still go out. */
    private val background: CoroutineScope,
    /** The app's sign-out, for a sign-in the home no longer takes (the time's-up screen tells it too). */
    val signedOut: () -> Unit,
    /** The playback settings now (Profile's Playback, story 55.09). */
    private val settings: () -> PlaybackValues = { PlaybackValues() },
    /** What the home has on now (chapters are read only when they are on). */
    private val features: () -> Capabilities = { Capabilities.AllOn },
    /**
     * The players for a video opening now (story 13.21: the engine is read at each video, so a
     * change in Profile applies to the next one; the video playing, and its reopens, keep theirs).
     */
    private val engine: () -> Players = { com.hamzalabs.maktaba.desktop.mpv.Engine.players() },
    private val proxyFor: (ApiClient) -> StreamProxy = ::StreamProxy,
    /** The time now, in milliseconds: when the stream was opened and when to renew it (a test gives its own clock). */
    private val nowMs: () -> Long = System::currentTimeMillis,
    /** A line for the problem report's log (the home's subtitles not read, story 13.20). */
    private val log: (String) -> Unit = { com.hamzalabs.maktaba.desktop.mpv.Engine.note(it) },
) {
    var request by mutableStateOf<PlayRequest?>(null)
        private set
    var player by mutableStateOf<Video?>(null)
        private set
    var problem by mutableStateOf<String?>(null)
        private set

    /**
     * The home has no transcode slot free (503 `transcode_busy`, Epic 59 story 59.05): no error,
     * the sentence shown while the stream is asked for again after the home's `Retry-After`.
     */
    var waiting by mutableStateOf<Failure?>(null)
        private set

    /**
     * The home said this account's watching time is over (Epic 57 story 57.15: 403
     * `parental-time`). The video has stopped and the time's-up screen shows; the home is not
     * asked again until [checkAgain].
     */
    var timeUp by mutableStateOf<TimeUp?>(null)
        private set

    /** How many times the home refused on time: each refusal's screen starts afresh (its own ask, its own PIN). */
    var refusals by androidx.compose.runtime.mutableIntStateOf(0)
        private set

    private fun timeIsUp(up: TimeUp) {
        refusals++
        timeUp = up
    }
    /**
     * The home ended the stream while it played (a progress post answered 404: the session is
     * gone, or the video is no longer this account's). The video has stopped; nothing asks again.
     */
    var endedByHome by mutableStateOf(false)
        private set

    /** The home could not check the account's time at the last progress post (503); the next one asks again. */
    var cannotCheck by mutableStateOf(false)
        private set

    /**
     * The playing video's library (null until known): a restricted account's time is asked for
     * with it, as a rule may be on one library only (story 57.15).
     */
    var libraryId by mutableStateOf<String?>(null)
        private set
    var playing by mutableStateOf(false)
        private set
    var positionMs by mutableLongStateOf(0L)
        private set
    var durationMs by mutableLongStateOf(0L)
        private set
    var ended by mutableStateOf(false)
        private set

    /** A reopen (a track or a quality) is under way. */
    var reopening by mutableStateOf(false)
        private set

    /** Why the last change did not take; the stream before it plays on. */
    var note by mutableStateOf<String?>(null)
        private set

    var audioOptions by mutableStateOf<List<AudioOption>>(emptyList())
        private set
    var audio by mutableStateOf<AudioOption?>(null)
        private set
    var subtitleOptions by mutableStateOf<List<SubtitleOption>>(emptyList())
        private set
    var subtitle by mutableStateOf<SubtitleOption?>(null)
        private set

    /** This video's subtitle size and colour, from the settings when it opened (a change applies to the next video). */
    var subtitleStyle by mutableStateOf(SubtitleStyle())
        private set

    /** The file's own subtitle tracks, once its player read them (null: not yet). */
    private val fileTracks = kotlinx.coroutines.flow.MutableStateFlow<List<FileSubtitle>?>(null)

    /**
     * The subtitle text at the current time, drawn over the picture. [marks]: in the font that
     * guesses vowel marks. One value: text drawn with another text's font could be a verse.
     */
    data class Caption(val text: String, val marks: Boolean = false)

    var shown by mutableStateOf<Caption?>(null)
        private set

    val caption: String? get() = shown?.text
    val captionMarks: Boolean get() = shown?.marks == true

    var ladder by mutableStateOf<List<QualityOption>>(emptyList())
        private set
    var quality by mutableStateOf(QualityOption.Auto)
        private set

    var chapters by mutableStateOf<List<Chapter>>(emptyList())
        private set

    var volume by mutableFloatStateOf(1f)
        private set
    var muted by mutableStateOf(false)
        private set

    val upNext = UpNextState()

    /** The audio and subtitle choice, kept for the next video (FR-34). */
    var choice = TrackChoice()
        private set

    /** The quality chosen while this home is signed in (null: the playback settings' default). */
    private var chosenQuality: QualityOption? = null

    private val proxy by lazy { proxyFor(client) }
    private var session: String? = null
    /** The session's `stream_sig`: its own paths (subtitles) are signed with it. */
    private var streamSig: String? = null
    private var hls = false
    /** The session plays the file as it is (its mode "direct"). */
    private var direct = false
    /** This video was opened again as a transcode after its file did not play as it is (once). */
    private var forced = false
    /** This video's players, chosen by [engine] when it was asked for ([play]). */
    private var players: Players = FxPlayers
    /** Whether this home knows [players]' profile (null: not asked yet; story 13.18). */
    private var homeKnowsProfile: Boolean? = null
    /** Where the stream last opened was to start (a forced transcode starts there too). */
    private var openedFromMs = 0L
    private var renewAt = Long.MAX_VALUE
    private var openedAt = 0L
    @Volatile private var failed: String? = null
    /**
     * The cues drawn as captions. [quranKnown]: Arabic, from a session that marks the Quran, so
     * the font that guesses vowel marks may draw those that are not. Kept with the cues, not the
     * session: a reopen keeps them.
     */
    private class CueTrack(val cues: List<Cue>, val quranKnown: Boolean)

    // the player's thread asks for captions while the UI's changes the track: both under [captionLock]
    private val captionLock = Any()
    private var cueTrack: CueTrack? = null

    /** Which choice of subtitles is on: a read begun for another one is dropped. */
    @Volatile private var subtitleTurn = 0

    /** The home's subtitle shown is drawn here, from its marked cues, and not by the player. */
    @Volatile private var drawnHere = false

    /** The caption at [ms]. */
    private fun captionAt(ms: Long) = synchronized(captionLock) {
        val track = cueTrack
        val now = track?.cues.orEmpty().showing(ms)
        shown = if (now.isEmpty()) null else Caption(
            now.joinToString("\n") { it.text },
            marks = track!!.quranKnown && subtitleStyle.font == SubtitleFont.Marks && now.none { it.quran },
        )
    }

    private fun drawCues(cues: List<Cue>, quranKnown: Boolean) = synchronized(captionLock) {
        cueTrack = CueTrack(cues, quranKnown)
        captionAt(positionMs)
    }
    private var running: Job? = null
    /** One open at a time: the watch's reopen, a quality or audio change and a lapse's reopen never overlap. Each video has its own ([stop] starts anew), so the next one never waits for an open of the one before. */
    private var opening = Mutex()
    /** The reopen after a lapsed lease (`no_heartbeat`); the session the last one gave, and when. */
    private var lapseReopen: Job? = null
    private var lapseReopened: String? = null
    private var lapseReopenedAt = 0L
    /** The running video's scope: its changes are its children, so another video or Close stops them. */
    private var video: CoroutineScope? = null
    /** Moves on with each [stop]: work begun for an earlier video sees it and drops what it made. */
    private var generation = 0
    private var currentLocal: String? = null
    /** The session's options: a direct file's other audio track asks for it as HLS. */
    private var audioTrack: Int? = null

    fun play(r: PlayRequest) {
        if (r.videoId == request?.videoId && problem == null && timeUp == null && !endedByHome && r.startSec == null) return
        stop()
        request = r
        players = engine()
        running = scope.launch { run(r) }
    }

    fun stop() {
        generation++
        running?.cancel()
        running = null
        video = null
        lapseReopen = null
        lapseReopened = null
        opening = Mutex()
        lapseReopenedAt = 0L
        val s = session
        if (s != null) {
            val at = (positionMs / 1000).toInt()
            background.launch {
                if (at > 0) client.reportProgress(s, at)
                client.closeStream(s)
            }
        }
        release(player)
        player = null
        session = null
        problem = null
        waiting = null
        timeUp = null
        endedByHome = false
        cannotCheck = false
        libraryId = null
        note = null
        request = null
        playing = false
        ended = false
        positionMs = 0
        durationMs = 0
        audioOptions = emptyList()
        audio = null
        subtitleOptions = emptyList()
        subtitle = null
        fileTracks.value = null
        streamSig = null
        subtitlesAt = null
        subtitlesFollow = null
        beforeChoice = null
        drawnHere = false
        clearCues()
        chapters = emptyList()
        ladder = emptyList()
        audioTrack = null
        currentLocal = null
        hls = false
        direct = false
        forced = false
        upNext.reset(null)
        proxy.forget()
    }

    /** The viewer's own tap on the time's-up screen: the same video again, from where it stopped. */
    fun checkAgain() {
        val r = request ?: return
        val up = timeUp ?: return
        play(r.copy(startSec = (up.positionMs / 1000).toInt()))
    }

    /** The proxy too: the app is closing or leaving this home. */
    fun close() {
        stop()
        proxy.close()
    }

    fun toggle() {
        player?.toggle()
    }

    fun seekTo(ms: Long) {
        player?.seek(ms.coerceAtLeast(0))
    }

    fun skip(deltaMs: Long) = seekTo(positionMs + deltaMs)

    fun changeVolume(v: Float) {
        volume = v.coerceIn(0f, 1f)
        if (volume > 0f) muted = false
        applySound()
    }

    fun toggleMute() {
        muted = !muted
        applySound()
    }

    /** N, Play now, or the countdown: the next video. */
    fun playNext() {
        upNext.playNow()?.let(::play)
    }

    /** S: subtitles off, or on in the last language (else the first). */
    fun toggleSubtitles() {
        if (subtitle != null) chooseSubtitle(null)
        else (subtitleOptions.firstOrNull { o -> choice.textLanguage?.let { o.language?.let { l -> sameLanguage(l, it) } } == true }
            ?: subtitleOptions.firstOrNull())?.let(::chooseSubtitle)
    }

    /** Subtitles in [o], or off (null); kept for the next video. */
    fun chooseSubtitle(o: SubtitleOption?) {
        // chosen again before the player answered: what was before it still is
        if (o != subtitle) beforeChoice = subtitle to choice
        choice = if (o == null) choice.copy(textOff = true, textLanguage = null) else choice.copy(textOff = false, textLanguage = o.language)
        putOn(o)
    }

    /** The subtitles shown, and the choice, before the last [chooseSubtitle]: back to them when the player cannot add a home's file. */
    private var beforeChoice: Pair<SubtitleOption?, TrackChoice>? = null

    /** The player could not draw [o] (a home's file mpv could not add): the choice before it stands, and the log says why. */
    private fun subtitleFailed(o: SubtitleOption, why: String) {
        log("subtitles: ${o.language ?: "?"} from the home could not be shown: $why")
        if (subtitle != o) return
        if (beforeChoice == null) {
            // picked by the settings, not by hand: the next one in its language (the file's own track)
            val at = subtitleOptions.indexOf(o)
            val next = subtitleOptions.drop(at + 1).takeIf { at >= 0 }
                ?.firstOrNull { n -> n.language?.let { l -> o.language?.let { sameLanguage(l, it) } } == true }
            if (next != null) return putOn(next)
        }
        val (was, wasChoice) = beforeChoice ?: (null to choice)
        choice = wasChoice
        beforeChoice = null
        // on screen again too, at its address now: captions went when the other was chosen
        putOn(was?.let { w -> subtitleOptions.firstOrNull { it.sameAs(w) } })
    }

    /**
     * Shows [o] (null: none): an HLS rendition's cues are drawn as captions (their read is the
     * caller's); a home's file or a file's track is drawn by the player itself (story 13.20).
     * But a home's Arabic file with the font of the marks: libmpv drops what says which cues are
     * the Quran, so those are captions too.
     */
    private fun showSubtitle(o: SubtitleOption?) {
        subtitle = o
        clearCues()
        drawnHere = o?.kind == SubtitleOption.Kind.Home && subtitleStyle.font == SubtitleFont.Marks && subtitlesAt?.quranMarked == true && arabic(o)
        player?.selectSubtitle(if (drawnHere) o?.asCaptions() else o)
    }

    private fun clearCues() = synchronized(captionLock) {
        subtitleTurn++
        cueTrack = null
        shown = null
    }

    /** [showSubtitle], and its cues read when they are drawn here. */
    private fun putOn(o: SubtitleOption?) {
        showSubtitle(o)
        if (o != null && (o.kind == SubtitleOption.Kind.Stream || drawnHere)) {
            // this choice's turn, not the one on when the read begins
            val turn = subtitleTurn
            video?.launch { loadCues(o, turn) }
        }
    }

    /** The same subtitle, at another session's address or not ([rehome]). */
    private fun SubtitleOption.sameAs(o: SubtitleOption) = copy(url = null) == o.copy(url = null)

    private fun arabic(o: SubtitleOption) = o.language?.let { sameLanguage(it, "ar") } == true

    /** What the player is told of a subtitle drawn as captions: nothing of its own shows. */
    private fun SubtitleOption.asCaptions() = copy(kind = SubtitleOption.Kind.Stream)

    /** Plays [o]'s audio from the same moment; kept for the next video. */
    fun chooseAudio(o: AudioOption) {
        if (o == audio) return
        choice = choice.copy(audioLanguage = o.language)
        video?.launch { switchAudio(o) }
    }

    /** Reopens the stream capped at [q] from the same moment; kept while this home is signed in. */
    fun chooseQuality(q: QualityOption) {
        if (q.height == quality.height) return
        chosenQuality = q
        video?.launch {
            val was = quality
            quality = q
            if (!reopen(kbps = q.maxBitrateKbps)) quality = was
        }
    }

    /** The video's work: its side reads are children of its job, so another video or Close stops them. */
    private suspend fun run(r: PlayRequest) = coroutineScope {
        video = this
        settings().let { subtitleStyle = SubtitleStyle(it.subtitleSize, it.subtitleColour, it.subtitleFont) }
        val start = r.startSec ?: resumeAt(r)
        quality = chosenQuality ?: settings().qualityWifi.let { s -> if (s.maxBitrateKbps == null) QualityOption.Auto else QualityOption(s.height, s.maxBitrateKbps) }
        libraryId = r.libraryId
        if (r.libraryId == null) launch { libraryId = runCatching { client.videoDetail(r.videoId).libraryId.ifEmpty { null } }.getOrNull() }
        launch { findNext(r) }
        if (features().isOn(Feature.CHAPTERS)) launch { chapters = runCatching { client.chapters(r.videoId) }.getOrDefault(emptyList()) }
        while (true) {
            open(fromMs = start * 1000L, kbps = quality.maxBitrateKbps)
            delay(busyRetryMs((waiting ?: break).retryAfterSec))
        }
        if (player != null) {
            launch { followTracks() }
            subtitlesFollow = launch { followSubtitles() }
            watch()
        }
    }

    private suspend fun resumeAt(r: PlayRequest): Int = try {
        val my = client.myVideo(r.videoId)
        ResumePosition.of(my.positionSec, my.completed, r.durationSec)
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        0
    }

    private suspend fun findNext(r: PlayRequest) {
        val queued = r.then.firstOrNull()?.let { it.copy(startSec = it.startSec ?: 0, then = r.then.drop(1)) }
        val next = queued ?: client.nextVideo(r.videoId)?.let { PlayRequest(it.id, it.displayTitle, it.durationSec, startSec = 0) }
        upNext.reset(next)
    }

    /** The stream's audio tracks once known: the person's choice (or the settings) applied (a direct file's in [ready]). */
    private suspend fun followTracks() {
        val plan = choice.plan(settings())
        if (hls) {
            val m = withTimeoutOrNull(15_000) { proxy.master.filterNotNull().first() } ?: return
            audioOptions = if (m.audio.size > 1) m.audio.map { AudioOption(it.name.ifBlank { null }, it.language, rendition = it.name) } else emptyList()
            audio = audioOptions.firstOrNull { o -> m.audio.firstOrNull { it.default }?.name == o.rendition } ?: audioOptions.firstOrNull()
            val lang = plan.audioLanguage
            val want = lang?.let { l -> audioOptions.getOrNull(pickTrack(audioOptions.map { it.language }, l) ?: -1) }
            if (lang != null && want != null && want != audio && want.language?.let { sameLanguage(it, lang) } == true) switchAudio(want)
        }
    }

    /** The menu's subtitles are being read for the stream playing now ([followSubtitles]). */
    private var subtitlesFollow: Job? = null

    /**
     * The Subtitles menu for the stream playing now, and the person's choice (or the settings)
     * applied to it: an HLS stream's renditions; a file played as it is by a player that draws
     * subtitles itself, the home's and the file's own (story 13.20). Read again when a reopen
     * turns the stream from a file into HLS or back.
     */
    private suspend fun followSubtitles() {
        val plan = choice.plan(settings())
        subtitleOptions = when {
            hls -> withTimeoutOrNull(15_000) { proxy.master.filterNotNull().first() }?.subtitles.orEmpty().filter { it.uri != null }.map(SubtitleOption::of)
            players.drawsSubtitles && features().isOn(Feature.SUBTITLES) -> directSubtitleOptions()
            else -> emptyList()
        }
        if (plan.textOn && subtitleOptions.isNotEmpty()) {
            // across both sources, the home's first when two share a language
            val at = pickTrack(subtitleOptions.map { it.language }, plan.textLanguage) ?: return
            val o = subtitleOptions[at]
            putOn(o)
        }
    }

    /**
     * A reopen turned the stream from a file into HLS or back (a quality cap, a forced transcode,
     * another audio track as HLS): the menu is read again for it. A file's own tracks and the
     * home's files leave with the file, and their choice with them; the person's language stays.
     */
    private fun refollowSubtitles() {
        subtitlesFollow?.cancel()
        beforeChoice = null
        subtitleOptions = emptyList()
        subtitle = null
        drawnHere = false
        clearCues()
        subtitlesFollow = video?.launch { followSubtitles() }
    }

    /**
     * A session the home's subtitles are read from: its `stream_sig`, and whether its streaming
     * service marks the Quran's cues (`quran_marked`). One value, so that a file is never taken
     * for marked on another session's word.
     */
    private class SubtitleHome(val session: String, val sig: String?, val quranMarked: Boolean)

    /** The one being opened or playing ([rehome]). */
    @Volatile private var subtitlesAt: SubtitleHome? = null

    /**
     * Direct play's two sources (story 13.20): the home's subtitles (`GET /api/videos/{id}/subtitles`,
     * each through the stream proxy under the session's own path), then the file's own tracks,
     * once its player has read them. Their addresses are made after that wait, for the session
     * then in use. A home that cannot answer leaves the file's tracks alone, and the problem
     * report's log says why.
     */
    private suspend fun directSubtitleOptions(): List<SubtitleOption> = coroutineScope {
        val r = request ?: return@coroutineScope emptyList()
        val home = async {
            try {
                client.videoSubtitles(r.videoId)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                val why = when (e) {
                    is ApiException.Status -> "HTTP ${e.code}"
                    is ApiException.NotReady -> "HTTP ${e.code} (not ready)"
                    is ApiException.SignedOut -> "signed out"
                    is ApiException.Transport -> "transport error"
                    is ApiException.Decoding -> "unexpected answer"
                    else -> e::class.simpleName ?: "error"
                }
                log("subtitles: the home's list of ${r.videoId} was not read: $why")
                emptyList()
            }
        }
        val file = withTimeoutOrNull(15_000) { fileTracks.filterNotNull().first() }.orEmpty()
        val listed = home.await()
        val at = subtitlesAt ?: return@coroutineScope emptyList()
        directSubtitles(listed, file) { homeSubtitleUrl(at.session, at.sig, it) }
    }

    /**
     * Where session [s] serves the home's subtitle [sub], through the proxy: a file beside the
     * video and Maktaba's transcription both at `subs/sidecar/{language}.vtt`; null for another.
     */
    private fun homeSubtitleUrl(s: String, sig: String?, sub: VideoSubtitle): String? = homeSubtitle(s, sig, sub)?.let(proxy::local)

    /** The same on the home itself; [marked]: with the Quran's cues marked. */
    private fun homeSubtitle(s: String, sig: String?, sub: VideoSubtitle, marked: Boolean = false): okhttp3.HttpUrl? {
        if (sub.source !in com.hamzalabs.maktaba.desktop.watch.HOME_SUBTITLE_SOURCES || sub.language.isBlank()) return null
        val path = "subs/sidecar/" + java.net.URLEncoder.encode(sub.language, Charsets.UTF_8).replace("+", "%20") + ".vtt"
        return client.home.newBuilder()
            .encodedPath("${client.basePath}/stream/${java.net.URLEncoder.encode(s, Charsets.UTF_8)}/$path")
            .query(null)
            .apply { if (!sig.isNullOrEmpty()) addQueryParameter("sig", sig) }
            .apply { if (marked) addQueryParameter("quran", "1") }
            .build()
    }

    /** The home's subtitles offered (and the one shown) at session [s]'s path (the session being opened, or back to the one playing). */
    private fun rehome(s: String, sig: String?, quranMarked: Boolean) {
        subtitlesAt = SubtitleHome(s, sig, quranMarked)
        fun at(o: SubtitleOption): SubtitleOption {
            if (o.kind != SubtitleOption.Kind.Home) return o
            val url = homeSubtitleUrl(s, sig, VideoSubtitle(language = o.language.orEmpty(), source = o.source.orEmpty())) ?: return o
            return o.copy(url = url)
        }
        if (subtitleOptions.none { it.kind == SubtitleOption.Kind.Home }) return
        subtitleOptions = subtitleOptions.map(::at)
        subtitle = subtitle?.let(::at)
    }

    /** Reads the cues of [o], put on at [turn] ([subtitleTurn]); nothing changes once another choice is on. */
    private suspend fun loadCues(o: SubtitleOption, turn: Int) {
        if (o.kind == SubtitleOption.Kind.Home) return loadHomeCues(o, turn)
        val r = o.rendition ?: return
        val before = subtitlesAt
        val read = try {
            proxy.cues(r)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            note = e.message ?: e.toString()
            return
        }
        // marked on the word of the very session they were read from
        val marked = listOfNotNull(before, subtitlesAt).any { it.session == read.session && it.quranMarked }
        if (turn == subtitleTurn) drawCues(read.cues, quranKnown = marked && arabic(o))
    }

    /** The marked cues of the home's file [o]; one that cannot be read is the player's to draw, in the usual font. */
    private suspend fun loadHomeCues(o: SubtitleOption, turn: Int) {
        while (true) {
            val at = subtitlesAt
            try {
                if (at?.quranMarked != true) throw IllegalStateException("the session marks nothing")
                val url = homeSubtitle(at.session, at.sig, VideoSubtitle(language = o.language.orEmpty(), source = o.source.orEmpty()), marked = true)
                val c = proxy.cues(url ?: throw IllegalStateException("no address"))
                if (turn == subtitleTurn) drawCues(c, quranKnown = true)
                return
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                if (turn != subtitleTurn) return
                // the stream was reopened meanwhile: asked of its new session
                if (subtitlesAt !== at) continue
                log("subtitles: ${o.language ?: "?"} from the home could not be read with its marks: ${e::class.simpleName}")
                drawnHere = false
                clearCues()
                player?.selectSubtitle(subtitle)
                return
            }
        }
    }

    private suspend fun switchAudio(o: AudioOption) {
        if (o.rendition != null) {
            // the same session: the proxy now gives JavaFX that rendition as the only audio
            val was = proxy.audio
            proxy.audio = o.rendition
            if (reload()) audio = o else proxy.audio = was
        } else if (player?.selectAudio(o.index) == true) {
            // libmpv switches a direct file's track in place
            audio = o
        } else {
            // a direct file: its first track plays as it is, another one as HLS
            val was = audioTrack
            audioTrack = o.index.takeIf { it > 0 }
            if (reopen(kbps = quality.maxBitrateKbps)) audio = o else audioTrack = was
        }
    }

    /** The same session in a new JavaFX player from the current moment (the master is read again). */
    private suspend fun reload(): Boolean {
        val url = currentLocal ?: return false
        val g = generation
        reopening = true
        return try {
            val at = positionMs
            val wasPlaying = playing
            val next = withContext(NonCancellable) { players.open(url, at, wasPlaying, events) }
            if (g != generation || !currentCoroutineContext().isActive) {
                next.dispose()
                throw CancellationException("The video was closed or replaced.")
            }
            release(player)
            player = next
            note = null
            true
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            note = e.message ?: e.toString()
            false
        } finally {
            reopening = false
        }
    }

    /** A new session from the current moment; the old one plays on when it fails. */
    private suspend fun reopen(kbps: Int?): Boolean {
        reopening = true
        try {
            val at = positionMs
            val before = session
            open(fromMs = at, kbps = kbps)
            return session != before && note == null
        } finally {
            reopening = false
        }
    }

    /**
     * Opens (or reopens) the stream at [fromMs]. The session in use is closed only once the
     * new one plays; a reopen that fails leaves the old stream playing, with a [note] of why.
     * One at a time: an open asked for while another is on its way waits for it.
     */
    private suspend fun open(fromMs: Long, kbps: Int? = quality.maxBitrateKbps) = opening.withLock { openNow(fromMs, kbps) }

    /**
     * The profile to ask for: [players]' own when this home lists it (story 13.18), else
     * desktop-player, which every home knows (a home reads a profile it does not know as its
     * 720p "generic"). Asked once per Playback; a home that cannot answer is taken as older.
     */
    private suspend fun profileForHome(): String {
        val want = players.profile
        if (want == STREAM_PROFILE) return want
        // a home that could not answer is asked again at the next open; only an answer is kept
        val knows = homeKnowsProfile ?: try {
            (want in client.streamCapabilities().clientProfiles).also { homeKnowsProfile = it }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            false
        }
        return if (knows) want else STREAM_PROFILE
    }

    /** A reopen of the video playing ([old] its session) that turns a file into HLS or back. */
    private fun modeChanged(old: String?, s: com.hamzalabs.maktaba.core.api.StreamSession) = old != null && s.isHls != hls

    private suspend fun openNow(fromMs: Long, kbps: Int? = quality.maxBitrateKbps) {
        val r = request ?: return
        val g = generation
        /** The video this open is for was closed or replaced (or its job is). */
        suspend fun stale() = g != generation || !currentCoroutineContext().isActive
        val old = session
        val oldHome = subtitlesAt
        try {
            val profile = profileForHome()
            openedFromMs = fromMs
            // story 13.19: what this machine plays goes with the players' own profile only (not
            // with desktop-player, an older home's), and not on a forced transcode, as on Android;
            // a home that refuses the key is asked again without it, and never sent it again
            val caps = if (profile == players.profile && profile != STREAM_PROFILE && !forced) players.deviceCaps() else null
            val s = withContext(NonCancellable) {
                client.openStream(
                    r.videoId, (fromMs / 1000).toInt(), profile, maxBitrateKbps = kbps,
                    audioTrack = audioTrack, format = if (audioTrack != null) "hls" else null,
                    deviceCaps = caps, forceTranscode = forced,
                )
            }
            try {
                if (stale()) throw CancellationException("The video was closed or replaced.")
                val url = s.playbackUrl(client.home) ?: throw IllegalStateException("The home gave no address to play.")
                client.waitUntilPlayable(url)
                if (stale()) throw CancellationException("The video was closed or replaced.")
                val local = proxy.local(url) ?: throw IllegalStateException("Not this home's stream.")
                // the home's subtitles are under the session's path: the new player adds the new session's
                rehome(s.sessionId, s.streamSig, s.quranMarked)
                if (modeChanged(old, s)) {
                    // a file becomes HLS or back: the new stream's tracks are read afresh
                    fileTracks.value = null
                    if (s.isHls) proxy.forgetMaster()
                }
                val next = withContext(NonCancellable) { players.open(local, fromMs, true, events) }
                if (stale()) {
                    next.dispose()
                    throw CancellationException("The video was closed or replaced.")
                }
                release(player)
                player = next
                currentLocal = local
            } catch (e: Throwable) {
                if (old != null && !stale()) rehome(old, streamSig, oldHome?.quranMarked == true)
                background.launch { client.closeStream(s.sessionId) }
                throw e
            }
            val changed = modeChanged(old, s)
            session = s.sessionId
            streamSig = s.streamSig
            hls = s.isHls
            if (changed) refollowSubtitles()
            direct = s.mode == "direct"
            ladder = QualityOption.of(s.ladder.ifEmpty { emptyList<Rung>() })
            // a default from the settings (720p at its own cap) is the ladder's rung of that height
            if (quality.height != null) ladder.firstOrNull { it.height == quality.height }?.let { quality = it }
            ended = false
            failed = null
            note = null
            waiting = null
            openedAt = nowMs()
            renewAt = (s.expiresMillis ?: Long.MAX_VALUE).let { if (it == Long.MAX_VALUE) it else it - 60_000 }
            if (old != null && old != s.sessionId) background.launch { client.closeStream(old) }
        } catch (e: CancellationException) {
            throw e
        } catch (e: ApiException.SignedOut) {
            stop()
            signedOut()
        } catch (e: Exception) {
            val over = ParentalTime.refusal(e)
            if (over != null) {
                // the account's time is over: nothing plays on, not the stream before either
                if (old != null) background.launch { client.closeStream(old) }
                session = null
                release(player)
                player = null
                playing = false
                waiting = null
                timeIsUp(over.copy(positionMs = fromMs))
                return
            }
            // every transcode slot is taken: with nothing playing (or a file that does not play
            // as it is) the stream is asked for again; a stream that plays is left playing
            val f = Failure.of(e)
            waiting = f.takeIf { it.kind == ErrorKind.TranscodeBusy && (old == null || (forced && direct)) }
            if (waiting != null) return
            if (old != null) {
                // the stream before keeps playing; say why the change did not take
                note = e.message ?: e.toString()
                return
            }
            release(player)
            player = null
            problem = e.message ?: e.toString()
        }
    }

    /** What this video's players tell it. */
    private val events = object : VideoEvents {
        override val volume: Float get() = this@Playback.volume
        override val muted: Boolean get() = this@Playback.muted
        // a direct file's track chosen in the player itself (libmpv) is kept by its next player
        override val audioIndex: Int get() = if (hls || audioTrack != null) 0 else audio?.index ?: 0

        // story 13.20: the subtitles the player draws itself, and their style, kept by its next player
        override val subtitleChoice: SubtitleOption? get() = subtitle?.let { if (drawnHere) it.asCaptions() else it }
            ?.takeIf { drawnHere || it.kind != SubtitleOption.Kind.Stream }
        override val subtitleStyle: SubtitleStyle get() = this@Playback.subtitleStyle
        override val subtitlesOn: Boolean get() = features().isOn(Feature.SUBTITLES)

        override fun ready(durationMs: Long?, audio: List<AudioOption>) = onReady(durationMs, audio)

        override fun subtitleTracks(tracks: List<FileSubtitle>) {
            fileTracks.value = tracks
        }

        override fun subtitleFailed(option: SubtitleOption, why: String) {
            scope.launch { this@Playback.subtitleFailed(option, why) }
        }

        override fun position(ms: Long) {
            positionMs = ms
            if (subtitle != null) captionAt(ms)
        }

        override fun playing(on: Boolean) {
            val was = playing
            playing = on
            // resumed: the home hears of it at once, as a time-limited account's stream is
            // served only while it does (story 57.14); the ten-second tick goes on from there
            if (on && !was) scope.launch { beat() }
        }

        override fun failed(why: String) {
            // story 13.18: a file that does not open or decode as it is (its picture never
            // started) opens once more as a transcode, from where it was to start; a failure
            // after it started is the watch loop's, as any player's
            if (direct && !forced && player?.started == false && players.profile != STREAM_PROFILE) {
                forced = true
                val at = positionMs.takeIf { it > 0 } ?: openedFromMs
                val scope = video ?: run { failed = why; return }
                scope.launch {
                    val before = session
                    while (true) {
                        open(fromMs = at)
                        delay(busyRetryMs((waiting ?: break).retryAfterSec))
                        if (session != before) break
                    }
                    if (session == before) failed = why
                }
                return
            }
            failed = why
        }

        override fun ended() {
            ended = true
        }
    }

    /**
     * A player is ready. A direct file's audio tracks are offered once known, and the kept
     * language (or the settings') is switched to when it is not the first track (story 55.08).
     */
    private fun onReady(length: Long?, tracks: List<AudioOption>) {
        durationMs = length ?: request?.durationSec?.let { (it * 1000).toLong() } ?: 0
        if (hls || tracks.size <= 1 || audioOptions.isNotEmpty()) return
        audioOptions = tracks
        audio = tracks.getOrNull(audioTrack ?: 0)
        val lang = choice.plan(settings()).audioLanguage ?: return
        if (audioTrack != null) return
        val at = pickTrack(tracks.map { it.language }, lang) ?: return
        val want = tracks[at]
        if (at > 0 && want.language?.let { sameLanguage(it, lang) } == true) video?.launch { switchAudio(want) }
    }

    private fun applySound() {
        player?.sound(volume, muted)
    }

    /**
     * Every second: Up next; every 10 s while open: the position; the end once; a reopen where
     * it is before the URL ends, or when the player failed (not again within 30 s of opening:
     * then it says why).
     */
    private suspend fun watch() {
        var told = false
        var second = 0
        while (currentCoroutineContext().isActive) {
            delay(1_000)
            if (player == null) return
            upNext.tick(positionMs, durationMs, ended, settings().autoplayNext)?.let {
                play(it)
                return
            }
            if (++second % 10 != 0) continue
            val s = session ?: return
            val at = positionMs
            if (ended) {
                if (!told) client.reportProgress(s, (at / 1000).toInt(), completed = true)
                told = true
                continue
            }
            // while it plays: the resume point, and a time-limited account's heartbeat
            if (at > 0 && (playing || failed != null)) {
                heard(s, client.reportProgress(s, (at / 1000).toInt()), at)
                if (player == null) return
            }
            // the stream is being opened again after a lapsed lease: that open is the only one
            if (lapseReopen?.isActive == true) continue
            // replaced while that post was out: the next tick looks at the stream that plays now
            if (session != s) continue
            val why = failed
            if (why != null && nowMs() - openedAt < 30_000) {
                release(player)
                player = null
                problem = why
                return
            }
            if (why != null || nowMs() >= renewAt) {
                // a renewal keeps the track and quality in force (the proxy keeps the audio)
                val wasPlaying = playing || why != null
                open(fromMs = at)
                if (!wasPlaying) player?.pause()
            }
        }
    }

    /** Posts where the video is now, and reads the home's answer. */
    private suspend fun beat() {
        val s = session ?: return
        val at = positionMs
        if (at <= 0 || ended) return
        heard(s, client.reportProgress(s, (at / 1000).toInt()), at)
    }

    /**
     * What the home said to a progress post of session [s] at [atMs] (Epic 57 stories 57.14,
     * 57.15): time over stops the video with the time's-up screen; a missing session is the
     * stream's end; "cannot check" is said and asked again with the next post.
     */
    private fun heard(s: String, answer: ProgressAnswer, atMs: Long) {
        // a post of a session since closed or replaced says nothing about what plays now
        if (session != s) return
        when (answer) {
            ProgressAnswer.Ok -> cannotCheck = false
            is ProgressAnswer.TimeOver -> {
                if (lapsed(s, answer.refusal.reason, atMs)) return
                halt()
                background.launch { client.closeStream(s) }
                timeIsUp(TimeUp(answer.refusal.reason, answer.refusal.nextAllowedAt, atMs))
            }
            ProgressAnswer.Ended -> if (!ended) {
                halt()
                endedByHome = true
            }
            is ProgressAnswer.CannotCheck -> cannotCheck = true
            is ProgressAnswer.Failed -> {}
        }
    }

    /**
     * `no_heartbeat` is not the time being over: session [s] sent no progress for a minute (a
     * long pause) and its lease lapsed. It is opened again once, at [atMs]; the home's answer to
     * that open says whether there is time ([open] shows time's up when there is not). While
     * that open is on its way it answers every further lapse (a resume's post and the watch's
     * can both be refused). The stream such a reopen gave lapsing again right after it stops.
     * False: this refusal stops the video.
     */
    private fun lapsed(s: String, reason: String, atMs: Long): Boolean {
        if (reason != TimeReason.NO_HEARTBEAT) return false
        // the stream is being opened again for a lapse already: that open answers this one too
        if (lapseReopen?.isActive == true) return true
        if (s == lapseReopened && nowMs() - lapseReopenedAt < LAPSE_REOPEN_ONCE_MS) return false
        val v = video ?: return false
        val wasPlaying = playing
        lapseReopen = v.launch {
            opening.withLock {
                // stopped, or already replaced (a renewal was on its way), while this waited its turn
                if (session != s) return@withLock
                openNow(fromMs = atMs)
                val now = session
                if (now != null && now != s) {
                    lapseReopened = now
                    lapseReopenedAt = nowMs()
                }
            }
            if (!wasPlaying) player?.pause()
        }
        return true
    }

    /** Nothing plays on: the player goes and the session is let go (the request stays for the screen). */
    private fun halt() {
        session = null
        release(player)
        player = null
        playing = false
        waiting = null
        cannotCheck = false
        upNext.reset(null)
    }

    private fun release(p: Video?) {
        p?.dispose()
    }

    companion object {
        fun fx(block: () -> Unit) = Platform.runLater(block)

        /** Runs [block] on the FX thread and waits for its result. */
        suspend fun <T> onFx(block: () -> T): T {
            val done = kotlinx.coroutines.CompletableDeferred<T>()
            Platform.runLater {
                try {
                    done.complete(block())
                } catch (e: Throwable) {
                    done.completeExceptionally(e)
                }
            }
            return done.await()
        }
    }
}
