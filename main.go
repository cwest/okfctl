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

package main

import (
	"fmt"
	"os"

	"github.com/cwest/okfctl/cmd"
)

// Build metadata injected at release time via -ldflags by goreleaser
// (see .goreleaser.yaml). A plain `go build` leaves these empty, in which
// case cmd keeps its "dev" defaults.
var (
	version = ""
	commit  = ""
	date    = ""
)

func main() {
	cmd.SetVersionInfo(version, commit, date)
	if err := cmd.Execute(); err != nil {
		// Under --format json the failure is already on stdout as an error
		// envelope; printing it again would put prose beside the JSON.
		if !cmd.ErrorReported(err) {
			fmt.Fprintln(os.Stderr, "okfctl:", err)
		}
		os.Exit(1)
	}
}
