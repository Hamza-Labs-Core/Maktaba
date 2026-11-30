package hostinfo

// Hardware tiers (Epic 59 story 59.04, design §6.4): Light, Standard and Strong, set by the
// memory limit alone. A tier sets defaults, never limits: every setting it drives stays
// changeable, and a setting the household set keeps its value. A GPU changes single
// defaults (a CUDA GPU the speech model, a video device the transcode limits), never the
// tier.

import (
	"math"
	"strconv"
	"strings"
)

// Tier is a hardware tier.
type Tier string

// The tiers.
const (
	TierLight    Tier = "light"
	TierStandard Tier = "standard"
	TierStrong   Tier = "strong"
)

// Rank orders the tiers (Light 1, Standard 2, Strong 3; 0: not a tier).
func (t Tier) Rank() int {
	switch t {
	case TierLight:
		return 1
	case TierStandard:
		return 2
	case TierStrong:
		return 3
	}
	return 0
}

// ParseTier reads a tier's name ("" and anything else: false).
func ParseTier(s string) (Tier, bool) {
	t := Tier(strings.ToLower(strings.TrimSpace(s)))
	return t, t.Rank() > 0
}

// The memory rules, in bytes.
const (
	GiB = uint64(1) << 30
	// MinMemory is setup's floor: a "4 GB" NAS reports about 3.6–3.8 GiB after the
	// kernel's share, and the epic promises 4 GB models.
	MinMemory = 7 * GiB / 2
	// LightBelow, LightBelowARM and StrongFrom are the tiers' edges.
	LightBelow    = 6 * GiB
	LightBelowARM = 8 * GiB
	StrongFrom    = 16 * GiB
)

// TierFor is the tier of a memory limit (Machine.Memory.LimitBytes) on arch: Light under
// 6 GiB (8 GiB on arm64), Standard under 16 GiB, Strong from 16 GiB. An unknown limit (0)
// is Strong: today's defaults.
func TierFor(limit uint64, arch string) Tier {
	switch {
	case limit == 0:
		return TierStrong
	case limit < LightBelow, arch == "arm64" && limit < LightBelowARM:
		return TierLight
	case limit < StrongFrom:
		return TierStandard
	}
	return TierStrong
}

// Speech models the tiers pick (faster-whisper names).
const (
	ModelBase  = "base"
	ModelSmall = "small"
	ModelTurbo = "large-v3-turbo"
)

// turboGPUMiB is the GPU memory large-v3-turbo needs on a GPU (the supervisor's smallest
// GPU plan: a smaller card transcribes on the CPU).
const turboGPUMiB = 4096

// Defaults is what a tier sets. A zero number means today's default (no cap).
type Defaults struct {
	Tier Tier `json:"tier"`
	// Postgres memory (59.02): shared_buffers, work_mem and maintenance_work_mem. On
	// Strong, shared_buffers is SharedBuffersPct of the memory limit, at most
	// StrongSharedBuffersMaxMB, and effective_cache_size half of it ("": Postgres's own).
	SharedBuffers      string `json:"shared_buffers"`
	SharedBuffersPct   int    `json:"shared_buffers_pct,omitempty"`
	EffectiveCacheSize string `json:"effective_cache_size,omitempty"`
	WorkMem            string `json:"work_mem"`
	MaintenanceWorkMem string `json:"maintenance_work_mem"`
	// PipelineWorkers caps the pipeline's worker processes, the main worker counted
	// (0: today's): Light's one main worker transcribes too.
	PipelineWorkers int `json:"pipeline_workers"`
	// Transcodes in software (with their tallest output, 0: any) and on a working
	// hardware encoder (59.05; 0: as many as the GPU takes).
	SoftwareTranscodes int `json:"software_transcodes"`
	SoftwareMaxHeight  int `json:"software_max_height"`
	HardwareTranscodes int `json:"hardware_transcodes"`
	// Speech to text (59.06): on by default, the model, why that model (SpeechLight,
	// SpeechCUDA, SpeechNoAVX2, SpeechARM; "": the tier's own) and whether transcription
	// waits for the quiet hours even for a single new file (Light).
	SpeechOn           bool   `json:"speech_on"`
	SpeechModel        string `json:"speech_model"`
	SpeechReason       string `json:"speech_reason,omitempty"`
	SpeechInQuietHours bool   `json:"speech_in_quiet_hours,omitempty"`
	// QuietHours is when heavy work runs (59.02; "": any time); SpritesInQuietHours
	// holds thumbnail sprites to it.
	QuietHours          string `json:"quiet_hours"`
	SpritesInQuietHours bool   `json:"sprites_in_quiet_hours"`
}

// DefaultQuietHours is Light's and Standard's window.
const DefaultQuietHours = "01:00-06:00"

// DefaultsFor is what tier t sets on machine m (the GPU and CPU features adjust speech).
//
// Speech (story 59.06): Light is off until turned on, then base, in the quiet hours only;
// Standard small (int8 on the CPU), base on a CPU without AVX2 (an older Atom with AVX but
// not AVX2 counts as without) or on ARM; Strong large-v3-turbo with AVX2 or CUDA, else small.
// A CUDA GPU (SpeechRaisedByGPU) raises any tier to large-v3-turbo.
func DefaultsFor(t Tier, m Machine) Defaults {
	switch t {
	case TierLight:
		d := Defaults{Tier: t, SharedBuffers: "256MB", WorkMem: "4MB", MaintenanceWorkMem: "64MB",
			PipelineWorkers: 1, SoftwareTranscodes: 1, SoftwareMaxHeight: 720, HardwareTranscodes: 2,
			SpeechModel: ModelBase, SpeechReason: SpeechLight, SpeechInQuietHours: true,
			QuietHours: DefaultQuietHours, SpritesInQuietHours: true}
		if SpeechRaisedByGPU(m) {
			d.SpeechModel = ModelTurbo
		}
		return d
	case TierStandard:
		d := Defaults{Tier: t, SharedBuffers: "512MB", WorkMem: "8MB", MaintenanceWorkMem: "128MB",
			PipelineWorkers: 2, SoftwareTranscodes: 2, SoftwareMaxHeight: 1080, HardwareTranscodes: 4,
			SpeechOn: true, SpeechModel: ModelSmall, QuietHours: DefaultQuietHours}
		switch {
		case SpeechRaisedByGPU(m):
			d.SpeechModel, d.SpeechReason = ModelTurbo, SpeechCUDA
		case m.Arch == "arm64":
			d.SpeechModel, d.SpeechReason = ModelBase, SpeechARM
		case !m.CPU.AVX2:
			d.SpeechModel, d.SpeechReason = ModelBase, SpeechNoAVX2
		}
		return d
	}
	d := Defaults{Tier: TierStrong, SharedBuffersPct: 25, WorkMem: "16MB", MaintenanceWorkMem: "256MB",
		SpeechOn: true, SpeechModel: ModelSmall}
	d.SharedBuffers = StrongSharedBuffers(m.Memory.LimitBytes)
	d.EffectiveCacheSize = StrongEffectiveCacheSize(m.Memory.LimitBytes)
	switch {
	case SpeechRaisedByGPU(m):
		d.SpeechModel = ModelTurbo
		if !m.CPU.AVX2 {
			d.SpeechReason = SpeechCUDA
		}
	case m.CPU.AVX2:
		d.SpeechModel = ModelTurbo
	case m.Arch == "arm64":
		d.SpeechReason = SpeechARM
	default:
		d.SpeechReason = SpeechNoAVX2
	}
	return d
}

// StrongSharedBuffersMaxMB caps Strong's shared_buffers: 32 GB. It was 4 GB until #1799's
// follow-up: on the owner's 96 GB Mac every semantic-search insert then read its 31 GB
// HNSW index (segment_embeddings_hnsw) from disk, about 1,000 pages a row, and the
// operating system's cache did not keep it (the external SSD served ~19,000 reads a
// second, ~18 rows a second for 14 index jobs). An HNSW insert walks the whole graph, so
// only memory Postgres holds for it keeps it fast: on a scaled copy, 77% of the index in
// shared_buffers wrote 5.3 times as many rows a second as 13%.
const StrongSharedBuffersMaxMB = 32 << 10

// StrongSharedBuffers is 25% of the memory limit, at most StrongSharedBuffersMaxMB, in MB
// ("24576MB" on 96 GB); an unknown limit gives Postgres's own default ("128MB"). It counts
// no other heavy service: StrongSharedBuffersBeside does.
func StrongSharedBuffers(limit uint64) string { return StrongSharedBuffersBeside(limit, Services{}) }

// StrongEffectiveCacheSize is half the memory limit, in MB: what the planner assumes
// shared_buffers and the operating system's cache hold together (Postgres's 4 GB default
// undercounts a large machine). An unknown limit leaves Postgres's own ("").
func StrongEffectiveCacheSize(limit uint64) string {
	return StrongEffectiveCacheSizeBeside(limit, Services{})
}

// Services are the machine's other heavy, long-lived memory users that Postgres shares it
// with: the bundled language model server, the speech workers, and the search index's
// worker (its embedding model). Each holds its memory for as long as it runs, beside
// Postgres's shared_buffers, which is held from the server's start to its stop.
type Services struct {
	// LLM: the bundled Ollama runs here (not off, no [llm] url elsewhere).
	LLM bool `json:"llm"`
	// SpeechWorkers run speech to text, each holding a model of SpeechWorkerMB (the main
	// worker's own transcription is not counted: it shares the main worker's memory).
	SpeechWorkers  int `json:"speech_workers"`
	SpeechWorkerMB int `json:"speech_worker_mb"`
	// IndexWorker: the search index runs in a worker of its own, with the embedding model.
	IndexWorker bool `json:"index_worker"`
}

// What each service is counted at: what it holds while it works, not its worst case.
//   - LLMReserveMB: Ollama with qwen2.5:7b (the default model) loaded, its context and
//     llama-server's buffers: 7.1 GB resident on the live home (2026-11-30), so 8 GB. Ollama
//     keeps one model loaded at a time here.
//   - IndexWorkerReserveMB: the index worker's process, its embedding model and a batch's
//     vectors: 0.7 GB resident on the live home, counted at 2 GB for the model's working
//     memory under load.
//   - A speech worker: its model's SpeechModel.WorkerMB (the model and 300 MB). On Apple
//     Silicon an MLX worker may grow towards MAKTABA_STT_GPU_GB under load, but it backs off
//     on its own below its MinFreePct of free memory, so its steady model is what is counted.
const (
	LLMReserveMB         = 8 << 10
	IndexWorkerReserveMB = 2 << 10
)

// ReservedMB is what s holds, in MB.
func (s Services) ReservedMB() uint64 {
	var mb uint64
	if s.LLM {
		mb += LLMReserveMB
	}
	if s.IndexWorker {
		mb += IndexWorkerReserveMB
	}
	if s.SpeechWorkers > 0 && s.SpeechWorkerMB > 0 {
		mb += uint64(s.SpeechWorkers) * uint64(s.SpeechWorkerMB)
	}
	return mb
}

// StrongSharedBuffersBeside is Strong's shared_buffers on a machine that also runs s: 25% of
// what the memory limit leaves after s (the usual rule of a quarter of the memory, taken of
// the memory Postgres actually shares with the operating system's cache rather than of all
// of it), at most StrongSharedBuffersMaxMB, and never under an eighth of the whole limit
// (so a machine with every service on still keeps a useful cache).
//
// Why: #1804 raised Strong's cap from 4 GB to 32 GB, since only memory Postgres holds keeps
// HNSW inserts fast (on a scaled copy, 77% of the index in shared_buffers wrote 5.3 times as
// many rows a second as 13%). On a Mac, shared_buffers is ordinary pageable memory: when
// the language model, the speech workers and the index's model take their share on top of
// it, macOS compresses and swaps, and the live home's 96 GB Mac ran with its swap full and
// about 40 GB compressed when its Postgres crashed (2026-11-30). Counting those services
// first keeps their memory and Postgres's from being promised twice. On that Mac (Ollama,
// two turbo speech workers, the index worker: 13.7 GB) it gives 20.6 GB instead of 24 GB,
// still about two thirds of its 31 GB vector index; a machine without them keeps #1804's
// 25%.
func StrongSharedBuffersBeside(limit uint64, s Services) string {
	if limit == 0 {
		return "128MB"
	}
	total := limit >> 20
	free := total - min(total, s.ReservedMB())
	mb := max(free/4, total/8)
	if mb > StrongSharedBuffersMaxMB {
		mb = StrongSharedBuffersMaxMB
	}
	if mb < 128 {
		mb = 128
	}
	return formatMB(mb)
}

// StrongEffectiveCacheSizeBeside is half of what the memory limit leaves after s, in MB (the
// planner's guess of what shared_buffers and the operating system's cache hold together:
// the services' memory is in neither). An unknown limit leaves Postgres's own ("").
func StrongEffectiveCacheSizeBeside(limit uint64, s Services) string {
	if limit == 0 {
		return ""
	}
	total := limit >> 20
	free := total - min(total, s.ReservedMB())
	return formatMB(max(free/2, 128))
}

// Beside is d with its Postgres memory sized for a machine with memory limit limit that also
// runs s: only Strong's depends on it (Light's and Standard's are fixed and small).
func (d Defaults) Beside(limit uint64, s Services) Defaults {
	if d.Tier != TierStrong {
		return d
	}
	d.SharedBuffers = StrongSharedBuffersBeside(limit, s)
	d.EffectiveCacheSize = StrongEffectiveCacheSizeBeside(limit, s)
	return d
}

func formatMB(mb uint64) string { return strconv.FormatUint(mb, 10) + "MB" }

// CUDAMiB is the memory of the largest NVIDIA GPU (0: none).
func (m Machine) CUDAMiB() uint64 {
	var best uint64
	for _, g := range m.GPU.NVIDIA {
		if g.MemoryMB > best {
			best = g.MemoryMB
		}
	}
	return best
}

// VideoDevice names the device video could use, for the tier's reason: the NVIDIA GPU,
// else the render node's maker (Intel, AMD), else "" (none).
func (m Machine) VideoDevice() string {
	if len(m.GPU.NVIDIA) > 0 {
		return m.GPU.NVIDIA[0].Name
	}
	for _, r := range m.GPU.Render {
		switch r.Driver {
		case "i915", "xe":
			return "Intel graphics"
		case "amdgpu", "radeon":
			return "AMD graphics"
		case "":
			return "a render device"
		default:
			return r.Driver
		}
	}
	return ""
}

// GB is bytes in GB for people: one decimal under 10 GB (a "4 GB" NAS shows 3.7), whole
// numbers above.
func GB(bytes uint64) float64 {
	g := float64(bytes) / float64(GiB)
	if g < 10 {
		return math.Round(g*10) / 10
	}
	return math.Round(g)
}

// Reason is why a tier was chosen: the memory limit in GB and the video device ("":
// none), as Settings → This machine says it ("Standard: 8 GB, no GPU for video").
type Reason struct {
	Tier     Tier    `json:"tier"`
	MemoryGB float64 `json:"memory_gb"`
	GPU      string  `json:"gpu"`
}

// ReasonFor is m's tier reason under t.
func ReasonFor(t Tier, m Machine) Reason {
	return Reason{Tier: t, MemoryGB: GB(m.Memory.LimitBytes), GPU: m.VideoDevice()}
}

// String is the reason in English.
func (r Reason) String() string {
	gpu := r.GPU
	if gpu == "" {
		gpu = "no GPU for video"
	}
	name := string(r.Tier)
	if name != "" {
		name = strings.ToUpper(name[:1]) + name[1:]
	}
	return name + ": " + trimFloat(r.MemoryGB) + " GB, " + gpu
}

func trimFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
