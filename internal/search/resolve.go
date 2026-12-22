// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package search

import (
	"fmt"

	"github.com/cwest/okfctl/internal/okfconfig"
)

// ResolveEmbedder returns the embedder named by --embedder. It is the one
// resolver okfctl-search, okfctl-api, and okfctl mcp serve share, so the three
// agree on which embedder answers a query (ADR 0009). "hash" is the
// zero-config offline default; "model2vec" loads a real static model from a
// local directory resolved flag-first, then config (`okfctl config set
// model_path`). okfctl never downloads a model at runtime, so an unset path is
// a clear, actionable error rather than a silent fallback to hash: a query
// answered by the wrong embedder is worse than one that refuses to run.
func ResolveEmbedder(name, modelPath string) (Embedder, error) {
	switch name {
	case "hash":
		return NewHashEmbedder(), nil
	case "model2vec":
		dir := modelPath
		if dir == "" {
			cfg, err := okfconfig.Load()
			if err != nil {
				return nil, fmt.Errorf("reading okfctl config: %w", err)
			}
			dir = cfg["model_path"]
		}
		if dir == "" {
			return nil, fmt.Errorf("--embedder model2vec needs a local model directory: run `okfctl config set model_path <dir>` or pass --model-path <dir>")
		}
		e, err := LoadModel2VecEmbedder(dir)
		if err != nil {
			return nil, fmt.Errorf("loading model2vec model from %s: %w", dir, err)
		}
		return e, nil
	default:
		return nil, fmt.Errorf("unknown embedder %q (available: hash, model2vec)", name)
	}
}
