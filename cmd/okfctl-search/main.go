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

// Command okfctl-search is the bundled semantic-search plugin. Its command
// tree lives in internal/searchcli so the reference generator can render it.
package main

import (
	"fmt"
	"os"

	"github.com/cwest/okfctl/internal/searchcli"
)

func main() {
	if err := searchcli.NewCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "okfctl-search:", err)
		os.Exit(1)
	}
}
