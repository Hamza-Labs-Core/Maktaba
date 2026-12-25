package pipeline

import (
	"context"
	"fmt"
)

// methodTranslate must match the "Translate" handler key in
// pipeline/src/maktaba_pipeline/grpc_server.py.
const methodTranslate = "/" + pipelineService + "/Translate"

// Translator is the search query translation RPC: a short query translated from source
// to target ("ar", "en") by the named model, on the home (a local model; the query never
// leaves it). A separate interface from Client so existing Client fakes need not
// implement it; the real client satisfies both.
type Translator interface {
	// Translate returns q in target. model names the model the caller expects: the
	// pipeline refuses a model it does not serve, so a cached translation is always the
	// named model's.
	Translate(ctx context.Context, q, source, target, model string) (string, error)
}

// Translate implements Translator over the JSON-on-gRPC wire.
//
// One attempt, outside the breaker: the search gives translation a budget of a second
// or two and runs without it when it is late or missing, so a retry could only make the
// search wait, and a slow model must not open the breaker that semantic search and
// transcription share.
func (c *realClient) Translate(ctx context.Context, q, source, target, model string) (string, error) {
	if c.conn == nil {
		return "", fmt.Errorf("pipeline gRPC client: not connected (%s)", c.detail)
	}
	req := map[string]any{"q": q, "source": source, "target": target, "model": model}
	out := map[string]any{}
	if err := c.conn.Invoke(withRequestID(ctx), methodTranslate, req, &out); err != nil {
		return "", &CallError{Method: methodTranslate, Target: c.addr, Err: err}
	}
	if v, present := out["error"]; present && v != nil && v != "" {
		return "", fmt.Errorf("pipeline: %v", v)
	}
	text, ok := out["text"].(string)
	if !ok {
		return "", fmt.Errorf("pipeline Translate: malformed response (missing text)")
	}
	return text, nil
}

// compile-time check: the real client is a Translator.
var _ Translator = (*realClient)(nil)
