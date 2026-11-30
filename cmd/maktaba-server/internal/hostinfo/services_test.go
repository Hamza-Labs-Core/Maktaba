package hostinfo

import "testing"

// Strong's Postgres memory beside the machine's other heavy services: a quarter of what they
// leave, at most 32 GB, never under an eighth of the whole; nothing else running keeps
// #1804's quarter of the memory.
func TestStrongMemoryBesideServices(t *testing.T) {
	turbo, _ := SpeechModelNamed(ModelTurbo)
	home := Services{LLM: true, SpeechWorkers: 2, SpeechWorkerMB: turbo.WorkerMB, IndexWorker: true}
	if got := home.ReservedMB(); got != 8192+2048+2*uint64(turbo.WorkerMB) {
		t.Fatalf("the live home's services hold %d MB", got)
	}
	cases := []struct {
		name          string
		limit         uint64
		s             Services
		shared, cache string
	}{
		// the owner's 96 GB Mac: Ollama, two turbo speech workers, the index worker (13.7 GB)
		{"96 GB with every service", 96 * GiB, home, "21057MB", "42114MB"},
		{"96 GB, nothing else", 96 * GiB, Services{}, "24576MB", "49152MB"},
		{"64 GB with every service", 64 * GiB, home, "12865MB", "25730MB"},
		{"32 GB with every service", 32 * GiB, home, "4673MB", "9346MB"},
		// the eighth: a quarter of the 2.3 GB the services leave would be 577 MB
		{"16 GB with every service", 16 * GiB, home, "2048MB", "1154MB"},
		{"512 GB with every service: the cap", 512 * GiB, home, "32768MB", "255106MB"},
		{"services past the limit", 8 * GiB, Services{LLM: true, SpeechWorkers: 4, SpeechWorkerMB: 4096}, "1024MB", "128MB"},
		{"limit unknown", 0, home, "128MB", ""},
	}
	for _, c := range cases {
		if got := StrongSharedBuffersBeside(c.limit, c.s); got != c.shared {
			t.Errorf("%s: shared_buffers %s, want %s", c.name, got, c.shared)
		}
		if got := StrongEffectiveCacheSizeBeside(c.limit, c.s); got != c.cache {
			t.Errorf("%s: effective_cache_size %s, want %s", c.name, got, c.cache)
		}
	}
	// only Strong depends on the services
	if d := DefaultsFor(TierStandard, Machine{}).Beside(96*GiB, home); d.SharedBuffers != "512MB" {
		t.Errorf("standard beside services: %s", d.SharedBuffers)
	}
	if d := DefaultsFor(TierStrong, Machine{Memory: Memory{LimitBytes: 96 * GiB}}).Beside(96*GiB, home); d.SharedBuffers != "21057MB" || d.EffectiveCacheSize != "42114MB" {
		t.Errorf("strong beside services: %+v", d)
	}
}
