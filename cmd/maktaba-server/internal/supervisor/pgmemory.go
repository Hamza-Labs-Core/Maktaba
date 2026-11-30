package supervisor

import (
	"os"

	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/config"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/hostinfo"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/llmserver"
	"github.com/Hamza-Labs-Core/Maktaba/cmd/maktaba-server/internal/pgbundle"
)

// The bundled Postgres's memory is sized around what else this supervisor runs
// (hostinfo.Defaults.Beside): pgbundle cannot plan those processes itself.
func init() { pgbundle.ServicesOf = ServicesOf }

// llmRuns reports whether cfg runs the bundled language model server here (tests replace it).
var llmRuns = func(cfg config.Config) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	_, ok, _ := llmserver.Resolve(cfg, exe)
	return ok
}

// planWorkers is PlanSTT's speech worker count (tests replace it).
var planWorkers = func(cfg config.Config) int { return PlanSTT(cfg).Workers }

// ServicesOf is the heavy services cfg runs on this machine beside Postgres: the bundled
// Ollama, the speech workers (PlanSTT's, each holding its model) when speech is on here, and
// the index worker.
func ServicesOf(cfg config.Config) hostinfo.Services {
	s := hostinfo.Services{LLM: llmRuns(cfg), IndexWorker: cfg.Pipeline.IndexWorkerOn()}
	sp := SpeechOf(cfg, speechMachine())
	if !sp.On {
		return s
	}
	n := planWorkers(cfg)
	if n <= 0 {
		return s
	}
	m, ok := hostinfo.SpeechModelNamed(sp.Model)
	if !ok { // an operator's own repo or folder: counted as the largest default
		m, _ = hostinfo.SpeechModelNamed(hostinfo.ModelTurbo)
	}
	s.SpeechWorkers, s.SpeechWorkerMB = n, m.WorkerMB
	return s
}
