package channel

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// OutputProfile is the fixed format every block of a channel is
// normalised to, so the persistent muxer can stream-copy block after
// block into one continuous output.
type OutputProfile struct {
	Width, Height int
	FPS           int
	VideoKbps     int
	AudioCodec    string // "aac" (default) | "ac3"
	AudioKbps     int
	// Encoder is "nvenc" (h264_nvenc), "videotoolbox" (h264_videotoolbox,
	// macOS) or "software" (libx264).
	Encoder string
	// SegmentSeconds is the HLS target segment duration.
	SegmentSeconds int
	// HLSListSize is the sliding window length (segments).
	HLSListSize int
	// VTSoftware: VideoToolbox may use Apple's software encoder (no
	// hardware encoder answered); VTPrioSpeed: ffmpeg has -prio_speed.
	VTSoftware  bool
	VTPrioSpeed bool
	// HLSSegmentOption is how this ffmpeg names the HLS muxer's options for its
	// segments: hls_segment_options (ffmpeg 5+) or hls_ts_options (4.x); empty:
	// hls_segment_options (HLSSegmentOptionFor detects it).
	HLSSegmentOption string
	// KeyintSeconds is the wall-clock IDR grid (story 33.4; default 2, 1-10;
	// lowered to a divisor of SegmentSeconds when it is not one).
	KeyintSeconds int
	// ReadrateCatchup: this ffmpeg has -readrate_catchup (7.1+; ReadrateCatchupFor
	// detects it). Its -re then reads a lagging input at only 1.05x until it has
	// caught up: a block whose encoder took 12 s to open stays 12 s behind the wall
	// clock for four minutes. With it, the input catches up at readrateCatchup.
	ReadrateCatchup bool
	// ReadAhead: this ffmpeg has -readrate_initial_burst (ReadAheadFor detects it), so
	// a block that starts late can make up its opening time (BlockInput.ReadAheadSec).
	ReadAhead bool
}

// Encoder names.
const (
	EncoderNVENC        = "nvenc"
	EncoderVideoToolbox = "videotoolbox"
	EncoderSoftware     = "software"
)

// DefaultProfile is 1080p30 H.264 6 Mb/s + AAC 192k stereo, 4 s segments.
func DefaultProfile() OutputProfile {
	return OutputProfile{Width: 1920, Height: 1080, FPS: 30, VideoKbps: 6000,
		AudioCodec: "aac", AudioKbps: 192, Encoder: EncoderSoftware,
		SegmentSeconds: 4, HLSListSize: 10}
}

func (p OutputProfile) normalised() OutputProfile {
	d := DefaultProfile()
	if p.Width <= 0 || p.Height <= 0 {
		p.Width, p.Height = d.Width, d.Height
	}
	// Even dimensions (yuv420p).
	p.Width -= p.Width % 2
	p.Height -= p.Height % 2
	if p.FPS <= 0 {
		p.FPS = d.FPS
	}
	if p.VideoKbps <= 0 {
		p.VideoKbps = d.VideoKbps
	}
	if p.AudioCodec != "ac3" {
		p.AudioCodec = "aac"
	}
	if p.AudioKbps <= 0 {
		p.AudioKbps = d.AudioKbps
	}
	if p.Encoder != EncoderNVENC && p.Encoder != EncoderVideoToolbox {
		p.Encoder = EncoderSoftware
	}
	if p.SegmentSeconds <= 0 {
		p.SegmentSeconds = d.SegmentSeconds
	}
	if p.HLSListSize <= 0 {
		p.HLSListSize = d.HLSListSize
	}
	p.KeyintSeconds = effectiveKeyint(p.KeyintSeconds, p.SegmentSeconds)
	return p
}

// BlockInput describes one block's ffmpeg invocation.
type BlockInput struct {
	// Kind: "file" (library media), "live" (stream URL), "slate".
	Kind        string
	Source      string  // file path or stream URL (file/live)
	SeekSec     float64 // input seek (file only)
	DurationSec float64 // output length (always set)
	HasVideo    bool    // source has a video stream (file/live)
	HasAudio    bool    // source has an audio stream; false → anullsrc
	HWDecode    bool    // add -hwaccel cuda (NVENC hosts, file inputs)

	// ReadAheadSec: how far ahead of real time the inputs may be read (file only; needs
	// OutputProfile.ReadAhead). -re counts from when ffmpeg has opened its inputs, so a
	// block that begins at now stays behind the wall clock by the time that took, for as
	// long as it airs. Reading ahead makes that up; the station's pacing (paceTo) holds
	// the output to the clock. Zero for a block started ahead of its boundary.
	ReadAheadSec float64

	Watermark *Watermark // overlaid on file/live
	// Strip is the channel strip drawn over the picture (nil: none).
	Strip      *StripInput
	stripFiles []string  // the files written for Strip (removed after the block)
	Loudnorm   *Loudnorm // applied to file/live audio when enabled

	// Slate visuals: SlateImage fills the frame (the loading picture);
	// else SlateLogo is centred on black; else plain black. SlateText is
	// drawn when FontFile is set.
	SlateImage string
	SlateLogo  string
	SlateText  string
	FontFile   string

	// TSOffsetSec shifts the block's output timestamps onto the channel
	// timeline so consecutive blocks are monotonic in the muxer. TSOffsetTicks,
	// when set, is the exact offset in 90 kHz ticks and wins (story 33.4: the
	// block's wall-clock start, TSOffsetTicks).
	TSOffsetSec   float64
	TSOffsetTicks int64
	// WallStart is the block's wall-clock start (on the frame grid,
	// AlignStart): its IDRs fall on wall-clock multiples of the keyframe
	// interval. Zero: every interval from the block's start, as before 33.4.
	WallStart time.Time
}

// BlockArgs builds the ffmpeg args for one block: read in real time
// (-re), normalise to the profile, write MPEG-TS to stdout.
func BlockArgs(p OutputProfile, in BlockInput) []string {
	p = p.normalised()
	W, H, fps := itoa(p.Width), itoa(p.Height), itoa(p.FPS)
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "error"}

	var filters []string
	nextInput := 0
	addInput := func(a ...string) int {
		args = append(args, a...)
		nextInput++
		return nextInput - 1
	}
	blackSrc := "color=c=black:s=" + W + "x" + H + ":r=" + fps
	silenceSrc := "anullsrc=channel_layout=stereo:sample_rate=48000"
	fitPad := "scale=" + W + ":" + H + ":force_original_aspect_ratio=decrease,pad=" + W + ":" + H +
		":(ow-iw)/2:(oh-ih)/2:color=black,setsar=1"

	// -re: an input read in real time; one that fell behind (an encoder that took
	// seconds to open, a stalled share) catches up at readrateCatchup
	re := []string{"-re"}
	if p.ReadrateCatchup {
		re = append(re, "-readrate_catchup", readrateCatchup)
	}
	if p.ReadAhead && in.Kind == "file" && in.ReadAheadSec > 0 {
		re = append(re, "-readrate_initial_burst", formatSec(in.ReadAheadSec))
	}
	withRe := func(a ...string) []string { return append(append([]string{}, re...), a...) }

	var vLabel, aMap string
	switch in.Kind {
	case "file", "live":
		var main []string
		if in.Kind == "file" {
			if in.HWDecode && in.HasVideo {
				switch p.Encoder {
				case EncoderNVENC:
					main = append(main, "-hwaccel", "cuda")
				case EncoderVideoToolbox:
					main = append(main, "-hwaccel", "videotoolbox")
				}
			}
			if in.SeekSec > 0 {
				main = append(main, "-ss", formatSec(in.SeekSec))
			}
		} else if isHTTP(in.Source) {
			main = append(main, "-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "5")
		}
		// Bound the INPUT to the block length too: filters with
		// look-ahead (loudnorm, dynaudnorm) then flush at EOF instead of making the
		// block overrun its slot by their latency.
		if in.DurationSec > 0 {
			main = append(main, "-t", formatSec(in.DurationSec))
		}
		main = append(main, withRe("-i", in.Source)...)
		src := addInput(main...)

		vIn := itoa(src) + ":v:0"
		if !in.HasVideo {
			vIn = itoa(addInput(withRe("-f", "lavfi", "-i", blackSrc)...)) + ":v"
		}
		// the first frame at t = 0 whatever the seek: the frames, and the
		// keyframe grid, then sit on the wall-clock frame grid (story 33.4)
		filters = append(filters, "["+vIn+"]setpts=PTS-STARTPTS,"+fitPad+",fps="+fps+",format=yuv420p[vb]")
		vLabel = "vb"
		if wm := in.Watermark; wm != nil && wm.Path != "" {
			wi := addInput(imageInput(wm.Path)...)
			ww := int(float64(p.Width)*wm.WidthPct/100.0) &^ 1
			if ww < 2 {
				ww = 2
			}
			m := int(float64(p.Height) * wm.MarginPct / 100.0)
			x, y := avoidStrip(wm.Position, m, in.Strip)
			filters = append(filters,
				"["+itoa(wi)+":v]scale="+itoa(ww)+":-2,format=rgba[wm]",
				"[vb][wm]overlay=x="+x+":y="+y+":shortest=1:format=auto,format=yuv420p[vo]")
			vLabel = "vo"
		}

		if in.HasAudio {
			chain := "[" + itoa(src) + ":a:0]aresample=async=1000"
			if ln := in.Loudnorm; ln != nil && ln.Enabled {
				chain += "," + loudnessFilter(*ln)
			}
			chain += ",aresample=48000,aformat=sample_fmts=fltp:channel_layouts=stereo[ao]"
			filters = append(filters, chain)
			aMap = "[ao]"
		} else {
			aMap = itoa(addInput("-f", "lavfi", "-i", silenceSrc)) + ":a"
		}

	default: // slate
		switch {
		case in.SlateImage != "":
			bi := addInput(withRe(imageInput(in.SlateImage)...)...)
			filters = append(filters, "["+itoa(bi)+":v]"+fitPad+",fps="+fps+",format=yuv420p[vb]")
		case in.SlateLogo != "":
			bi := addInput(withRe("-f", "lavfi", "-i", blackSrc)...)
			li := addInput(imageInput(in.SlateLogo)...)
			box := itoa((p.Width*2/5)&^1) + ":" + itoa((p.Height*2/5)&^1)
			filters = append(filters,
				"["+itoa(li)+":v]scale="+box+":force_original_aspect_ratio=decrease,format=rgba[logo]",
				"["+itoa(bi)+":v][logo]overlay=x=(W-w)/2:y=(H-h)/2:shortest=1,fps="+fps+",format=yuv420p[vb]")
		default:
			bi := addInput(withRe("-f", "lavfi", "-i", blackSrc)...)
			filters = append(filters, "["+itoa(bi)+":v]format=yuv420p[vb]")
		}
		vLabel = "vb"
		if in.SlateText != "" && in.FontFile != "" {
			filters[len(filters)-1] = strings.TrimSuffix(filters[len(filters)-1], "[vb]") +
				",drawtext=fontfile='" + escapeFilterPath(in.FontFile) + "':text='" + escapeDrawtext(in.SlateText) +
				"':fontcolor=white:fontsize=" + itoa(p.Height/20) +
				":x=(w-text_w)/2:y=h-text_h-" + itoa(p.Height/10) + "[vb]"
		}
		aMap = itoa(addInput("-f", "lavfi", "-i", silenceSrc)) + ":a"
	}

	if in.Strip != nil {
		filters = append(filters, "["+vLabel+"]"+in.Strip.Filters()+"[vs]")
		vLabel = "vs"
	}
	args = append(args, "-filter_complex", strings.Join(filters, ";"),
		"-map", "["+vLabel+"]", "-map", aMap)
	args = append(args, videoEncoderArgs(p, in.WallStart)...)
	args = append(args, audioEncoderArgs(p)...)
	if in.DurationSec > 0 {
		args = append(args, "-t", formatSec(in.DurationSec))
	}
	offset := formatSec(in.TSOffsetSec)
	if in.TSOffsetTicks > 0 {
		offset = TSOffsetSeconds(in.TSOffsetTicks)
	}
	args = append(args,
		"-max_muxing_queue_size", "4096",
		"-output_ts_offset", offset,
		// the timestamps are the timeline's exactly (no mux delay added) and
		// the stream layout is fixed (story 33.4)
		"-mpegts_copyts", "1")
	args = append(args, tsLayoutArgs()...)
	args = append(args,
		// Flag each block's first packets as a discontinuity so the
		// muxer's demuxer doesn't treat the CC reset as corruption.
		"-mpegts_flags", "+initial_discontinuity",
		"-f", "mpegts", "pipe:1")
	return args
}

// tsLayoutArgs fix the PMT PID, the first elementary stream PID and the service
// id of an MPEG-TS output (story 33.4 AC3).
func tsLayoutArgs() []string {
	return []string{"-mpegts_pmt_start_pid", itoa(TSPMTPID), "-mpegts_start_pid", itoa(TSVideoPID),
		"-mpegts_service_id", itoa(TSServiceID)}
}

// hlsSegmentOptions are the same options for the HLS segments.
func hlsSegmentOptions() string {
	return "mpegts_copyts=1:mpegts_pmt_start_pid=" + itoa(TSPMTPID) + ":mpegts_start_pid=" + itoa(TSVideoPID) +
		":mpegts_service_id=" + itoa(TSServiceID)
}

// videoEncoderArgs: H.264 CBR-ish, closed GOPs without B-frames, an IDR on
// every wall-clock multiple of KeyintSeconds (phase: the block's first one).
func videoEncoderArgs(p OutputProfile, start time.Time) []string {
	k := p.KeyintSeconds
	if k <= 0 {
		k = effectiveKeyint(0, p.SegmentSeconds)
	}
	gop := itoa(p.FPS * k)
	rate := itoa(p.VideoKbps) + "k"
	buf := itoa(p.VideoKbps*2) + "k"
	kf := keyframeArg(start, k, p.FPS)
	switch p.Encoder {
	case EncoderNVENC:
		return []string{"-c:v", "h264_nvenc", "-preset", "p4", "-tune", "ll", "-rc", "cbr",
			"-b:v", rate, "-maxrate", rate, "-bufsize", buf, "-profile:v", "high",
			"-g", gop, "-bf", "0", "-flags", "+cgop", "-forced-idr", "1", "-force_key_frames", kf}
	case EncoderVideoToolbox:
		return videoToolboxArgs(p, rate, buf, start)
	}
	return []string{"-c:v", "libx264", "-preset", "veryfast", "-profile:v", "high",
		"-b:v", rate, "-maxrate", rate, "-bufsize", buf, "-bf", "0", "-flags", "+cgop",
		"-g", gop, "-keyint_min", gop, "-sc_threshold", "0", "-force_key_frames", kf}
}

// keyframeArg: the wall-clock grid of k seconds when the block's start is
// known, else every k seconds from the block's start (before 33.4).
func keyframeArg(start time.Time, k, fps int) string {
	if !start.IsZero() {
		return KeyframeExpr(KeyframePhase(start, k, fps), k, fps)
	}
	return "expr:gte(t,n_forced*" + itoa(k) + ")"
}

// videoToolboxArgs: Apple's hardware encoder for live output: real-time
// priority (and speed over quality where this ffmpeg has -prio_speed),
// the hardware encoder only unless none answered (-allow_sw), bitrate held
// near constant by -b:v / -maxrate / -bufsize, no B-frames, and an IDR on
// every wall-clock multiple of the keyframe interval like the other encoders
// (story 33.4: the splice grid, and so at every HLS segment boundary). The GOP
// was one segment long (4 s) before: half the grid's IDRs missing, so every
// staging verification on a Mac failed ts.conformity (2026-10-28, TV change #53).
func videoToolboxArgs(p OutputProfile, rate, buf string, start time.Time) []string {
	k := p.KeyintSeconds
	if k <= 0 {
		k = effectiveKeyint(0, p.SegmentSeconds)
	}
	allowSW := "0"
	if p.VTSoftware {
		allowSW = "1"
	}
	args := []string{"-c:v", "h264_videotoolbox", "-realtime", "1", "-allow_sw", allowSW}
	if p.VTPrioSpeed {
		args = append(args, "-prio_speed", "1")
	}
	gop := itoa(p.FPS * k)
	return append(args, "-b:v", rate, "-maxrate", rate, "-bufsize", buf, "-profile:v", "high",
		"-g", gop, "-bf", "0", "-force_key_frames", keyframeArg(start, k, p.FPS))
}

func audioEncoderArgs(p OutputProfile) []string {
	codec := "aac"
	if p.AudioCodec == "ac3" {
		codec = "ac3"
	}
	return []string{"-c:a", codec, "-b:a", itoa(p.AudioKbps) + "k", "-ar", "48000", "-ac", "2"}
}

// loudnessFilter is the programme-audio leveller. speechnorm is dizqueTV's
// default (e=6.25:r=0.00001:l=1): no look-ahead, so nothing is delayed.
func loudnessFilter(l Loudnorm) string {
	switch l.Filter {
	case "dynaudnorm":
		return "dynaudnorm=f=250:g=15"
	case "loudnorm":
		t := l.TargetLUFS
		if t == 0 {
			t = DefaultTargetLUFS
		}
		return "loudnorm=I=" + strconv.FormatFloat(t, 'f', -1, 64) + ":TP=-1.5:LRA=11"
	}
	e := l.Expansion
	if e < 1 {
		e = DefaultExpansion
	}
	return "speechnorm=e=" + strconv.FormatFloat(e, 'f', -1, 64) + ":r=0.00001:l=1"
}

// imageInput returns the input args for a still or animated overlay. An
// animated GIF loops forever (-ignore_loop 0); stills loop as a frame.
func imageInput(path string) []string {
	if strings.EqualFold(filepath.Ext(path), ".gif") {
		return []string{"-ignore_loop", "0", "-i", path}
	}
	return []string{"-loop", "1", "-i", path}
}

func overlayXY(position string, margin int) (string, string) {
	m := itoa(margin)
	switch position {
	case "top-left":
		return m, m
	case "bottom-left":
		return m, "H-h-" + m
	case "bottom-right":
		return "W-w-" + m, "H-h-" + m
	default: // top-right
		return "W-w-" + m, m
	}
}

// MuxerArgs builds the persistent per-channel muxer: MPEG-TS blocks in on
// stdin, stream-copied into (1) a sliding live HLS window in outDir and
// (2) a continuous MPEG-TS on stdout for the fan-out hub.
//
// -copyts keeps the blocks' channel-timeline timestamps, so a restarted
// muxer continues the same timeline; restart also marks an HLS
// discontinuity.
//
// -correct_ts_overflow 0: the timestamps are the wall clock's modulo 2^33 (story
// 33.4), so they pass through as they are. ffmpeg's demuxer otherwise "corrects" a
// stream whose first timestamp falls within 60 s before the 33-bit wrap by taking
// 2^33 off; the output then started at zero, 30-40 s ahead of the wall clock, for
// as long as that muxer ran (a muxer restart or a failover in that minute, issue
// #790). A muxer running across the wrap needs no correction: its HLS and TS
// outputs write timestamps modulo 2^33 as well.
func MuxerArgs(p OutputProfile, outDir string, restart bool) []string {
	p = p.normalised()
	dir := filepath.ToSlash(outDir)
	hlsFlags := "delete_segments+independent_segments+omit_endlist+program_date_time+temp_file"
	if restart {
		hlsFlags += "+discont_start"
	}
	return []string{
		"-hide_banner", "-nostats", "-loglevel", "warning",
		"-fflags", "+genpts", "-copyts",
		"-probesize", "1000000", "-analyzeduration", "1500000",
		"-correct_ts_overflow", "0",
		"-f", "mpegts", "-i", "pipe:0",
		"-map", "0:v:0", "-map", "0:a:0", "-c", "copy",
		"-f", "hls",
		"-" + hlsSegOpt(p.HLSSegmentOption), hlsSegmentOptions(),
		"-hls_time", itoa(p.SegmentSeconds),
		"-hls_list_size", itoa(p.HLSListSize),
		"-hls_delete_threshold", itoa(hlsDeleteThreshold),
		"-hls_flags", hlsFlags,
		"-hls_start_number_source", "epoch",
		"-hls_segment_filename", dir + "/seg-%d.ts",
		dir + "/index.m3u8",
		"-map", "0:v:0", "-map", "0:a:0", "-c", "copy",
		"-mpegts_copyts", "1", "-mpegts_pmt_start_pid", itoa(TSPMTPID), "-mpegts_start_pid", itoa(TSVideoPID),
		"-mpegts_service_id", itoa(TSServiceID),
		"-f", "mpegts", "-mpegts_flags", "+resend_headers", "pipe:1",
	}
}

// MasterPlaylist is the single-rendition master written next to the
// live index so players that want a master get one.
func MasterPlaylist(p OutputProfile) string {
	p = p.normalised()
	audio := "mp4a.40.2"
	if p.AudioCodec == "ac3" {
		audio = "ac-3"
	}
	bw := (p.VideoKbps + p.AudioKbps) * 1000 * 11 / 10
	return fmt.Sprintf("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-INDEPENDENT-SEGMENTS\n"+
		"#EXT-X-STREAM-INF:BANDWIDTH=%d,RESOLUTION=%dx%d,FRAME-RATE=%d,CODECS=\"avc1.640028,%s\"\nindex.m3u8\n",
		bw, p.Width, p.Height, p.FPS, audio)
}

func isHTTP(u string) bool {
	l := strings.ToLower(u)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// escapeFilterPath escapes a path for use inside a single-quoted filter
// option (Windows drive colons and backslashes).
func escapeFilterPath(p string) string {
	p = filepath.ToSlash(p)
	p = strings.ReplaceAll(p, `'`, `'\''`)
	return strings.ReplaceAll(p, ":", `\:`)
}

func escapeDrawtext(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `'`, "’", ":", `\:`, "%", `\%`)
	return r.Replace(s)
}

// formatSec renders seconds with millisecond precision, trimming zeros.
func formatSec(s float64) string {
	str := strconv.FormatFloat(s, 'f', 3, 64)
	if strings.Contains(str, ".") {
		str = strings.TrimRight(str, "0")
		str = strings.TrimRight(str, ".")
	}
	return str
}

func itoa(i int) string { return strconv.Itoa(i) }

func hlsSegOpt(name string) string {
	if name == "" {
		return "hls_segment_options"
	}
	return name
}

var (
	hlsOptMu    sync.Mutex
	hlsOptCache = map[string]string{}
)

// readrateCatchup is the input rate while an input catches up with the wall clock.
const readrateCatchup = "2"

// lateReadAhead is how far a file block that begins at now may be read ahead of real
// time: more than a file on a network share takes to open on a busy host (0.5-2.6 s
// measured on 2026-12-29, TV change #143).
const lateReadAhead = 4 * time.Second

var (
	longHelpMu    sync.Mutex
	longHelpCache = map[string]string{}
)

// hasLongOption reports whether the ffmpeg binary knows an option (its help is asked
// for once per binary; a binary that does not answer is asked no more).
func hasLongOption(ffmpeg, option string) bool {
	longHelpMu.Lock()
	defer longHelpMu.Unlock()
	help, ok := longHelpCache[ffmpeg]
	if !ok {
		out, err := exec.Command(ffmpeg, "-hide_banner", "-h", "long").CombinedOutput() //nolint:gosec // the configured ffmpeg
		if err == nil {
			help = string(out)
		}
		longHelpCache[ffmpeg] = help
	}
	return strings.Contains(help, option+" ")
}

// ReadrateCatchupFor reports whether the ffmpeg binary has -readrate_catchup (7.1+;
// before it, -re read a lagging input as fast as it could, so it caught up anyway).
func ReadrateCatchupFor(ffmpeg string) bool { return hasLongOption(ffmpeg, "-readrate_catchup") }

// ReadAheadFor reports whether the ffmpeg binary has -readrate_initial_burst.
func ReadAheadFor(ffmpeg string) bool { return hasLongOption(ffmpeg, "-readrate_initial_burst") }

// HLSSegmentOptionFor is the name the ffmpeg binary gives the HLS muxer's
// segment options (asked once per binary): hls_segment_options, or the older
// hls_ts_options of ffmpeg 4.x.
func HLSSegmentOptionFor(ffmpeg string) string {
	hlsOptMu.Lock()
	defer hlsOptMu.Unlock()
	if v, ok := hlsOptCache[ffmpeg]; ok {
		return v
	}
	v := "hls_segment_options"
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-h", "muxer=hls").CombinedOutput(); err == nil && //nolint:gosec // the configured ffmpeg
		!strings.Contains(string(out), "hls_segment_options") && strings.Contains(string(out), "hls_ts_options") {
		v = "hls_ts_options"
	}
	hlsOptCache[ffmpeg] = v
	return v
}
