package supervisor

import (
	"testing"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/hostinfo"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/pgbundle"
)

// The services the bundled Postgres's memory is sized around: the bundled Ollama when it
// runs, the speech workers PlanSTT plans (each its model's memory) when speech is on, and
// the index worker; the hook is the one pgbundle calls.
func TestServicesOf(t *testing.T) {
	fakeMachine(t, true, 96)
	prevL, prevW := llmRuns, planWorkers
	t.Cleanup(func() { llmRuns, planWorkers = prevL, prevW })
	llmRuns = func(config.Config) bool { return true }
	planWorkers = func(config.Config) int { return 2 }
	cfg := config.Defaults()
	cfg.Server.Tier = "strong"
	turbo, _ := hostinfo.SpeechModelNamed(hostinfo.ModelTurbo)
	if got := ServicesOf(cfg); got != (hostinfo.Services{LLM: true, SpeechWorkers: 2, SpeechWorkerMB: turbo.WorkerMB, IndexWorker: true}) {
		t.Fatalf("the home Mac: %+v", got)
	}
	cfg.Transcription.Speech = "off"
	cfg.Pipeline.IndexWorker = "off"
	llmRuns = func(config.Config) bool { return false }
	if got := ServicesOf(cfg); got != (hostinfo.Services{}) {
		t.Fatalf("speech, the index worker and the LLM off: %+v", got)
	}
	cfg.Transcription.Speech, cfg.Transcription.Model = "on", "/models/my-whisper"
	if got := ServicesOf(cfg); got.SpeechWorkers != 2 || got.SpeechWorkerMB != turbo.WorkerMB {
		t.Fatalf("an operator's own model counts as turbo: %+v", got)
	}
	if pgbundle.ServicesOf == nil {
		t.Fatal("the supervisor does not hand pgbundle its services")
	}
}
