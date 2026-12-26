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

package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// livePollHarness runs the page's live block with a scripted /api/version and
// a counting load(). Each scripted answer is one poll: a version string, null
// for a failed request, or "hidden" for a tick while the tab is hidden. The
// second argument lists the load() calls (1-based) that reject, as a failed
// /graph.json fetch would. It prints how many times the page fetched the
// version, called load(), and drew successfully.
const livePollHarness = `
const script = JSON.parse(require('fs').readFileSync(process.argv[2], 'utf8'));
const failLoads = JSON.parse(require('fs').readFileSync(process.argv[3], 'utf8'));
const document = { hidden: false };
let loads = 0, draws = 0, asks = 0, i = 0;
function load() {
  loads++;
  if (failLoads.includes(loads)) return Promise.reject(new Error('graph fetch failed'));
  draws++;
  return Promise.resolve();
}
const timers = [];
function setTimeout(fn) { timers.push(fn); }
function fetch(url) {
  if (url !== '/api/version') throw new Error('unexpected fetch ' + url);
  asks++;
  const v = script[i++];
  if (v === null || v === undefined) return Promise.reject(new Error('down'));
  return Promise.resolve({ ok: true, json: () => Promise.resolve({ version: v }) });
}
let start = load;
const api = {};
LIVE_BLOCK
const trace = [];
(async () => {
  start();
  for (let step = 0; step < 50; step++) {
    await new Promise(r => setImmediate(r));
    if (step % 5 === 4) {
      trace.push(loads);
      if (!timers.length) break;
      if (script[i] === 'hidden') { i++; document.hidden = true; } else document.hidden = false;
      timers.shift()();
    }
  }
  console.log(JSON.stringify({ asks, loads, draws, trace }));
})();
`

type pollReport struct {
	Asks  int   `json:"asks"`
	Loads int   `json:"loads"`
	Draws int   `json:"draws"`
	Trace []int `json:"trace"`
}

func runLivePoll(t *testing.T, script []any) pollReport {
	t.Helper()
	return runLivePollFailing(t, script, nil)
}

// runLivePollFailing is runLivePoll with the listed load() calls rejecting.
func runLivePollFailing(t *testing.T, script []any, failLoads []int) pollReport {
	t.Helper()
	if failLoads == nil {
		failLoads = []int{}
	}
	node := nodeBin(t)
	page := string(indexHTML)
	i, j := strings.Index(page, htmlLiveBegin), strings.Index(page, htmlLiveEnd)
	if i < 0 || j < i {
		t.Fatal("serve page has no live block")
	}
	dir := t.TempDir()
	js := filepath.Join(dir, "poll.js")
	if err := os.WriteFile(js, []byte(strings.Replace(livePollHarness, "LIVE_BLOCK", page[i:j], 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	spec, _ := json.Marshal(script)
	sp := filepath.Join(dir, "script.json")
	if err := os.WriteFile(sp, spec, 0o600); err != nil {
		t.Fatal(err)
	}
	fails, _ := json.Marshal(failLoads)
	fp := filepath.Join(dir, "fails.json")
	if err := os.WriteFile(fp, fails, 0o600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	c := exec.Command(node, js, sp, fp)
	c.Stdout, c.Stderr = &out, &stderr
	if err := c.Run(); err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	var r pollReport
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("harness output %q: %v", out.String(), err)
	}
	return r
}

// Negative control: a version that never moves draws once and never again,
// however many polls run.
func TestServePageLive_UnchangedVersionNeverRedraws(t *testing.T) {
	r := runLivePoll(t, []any{"v1", "v1", "v1", "v1", "v1", "v1"})
	if r.Loads != 1 {
		t.Fatalf("loads = %d for an unchanged version (%+v), want 1", r.Loads, r)
	}
	if r.Asks < 5 {
		t.Fatalf("asks = %d, want the page to keep polling", r.Asks)
	}
}

// Positive control: each change of version redraws exactly once.
func TestServePageLive_ChangedVersionRedrawsOnce(t *testing.T) {
	r := runLivePoll(t, []any{"v1", "v1", "v2", "v2", "v2", "v3", "v3"})
	if r.Loads != 3 {
		t.Fatalf("loads = %d for v1→v2→v3 (%+v), want 3 (first draw + two changes)", r.Loads, r)
	}
}

// A failed poll (serve restarting, say) neither redraws nor stops the poll,
// and a hidden tab skips polls until it is shown again.
func TestServePageLive_FailedAndHiddenPollsKeepGoing(t *testing.T) {
	r := runLivePoll(t, []any{"v1", nil, "hidden", "v1", nil, "v2", "v2"})
	if r.Loads != 2 {
		t.Fatalf("loads = %d (%+v), want 2 (first draw + the v2 change)", r.Loads, r)
	}
}

// A failed first draw (the /graph.json fetch rejects) must not mark the page
// current: the next poll, with the version unchanged, draws again. Otherwise
// the page stays blank until the bundle changes.
func TestServePageLive_FailedFirstLoadRetries(t *testing.T) {
	r := runLivePollFailing(t, []any{"v1", "v1", "v1", "v1"}, []int{1})
	if r.Loads != 2 || r.Draws != 1 {
		t.Fatalf("loads=%d draws=%d (%+v), want the failed first draw retried once: loads=2 draws=1", r.Loads, r.Draws, r)
	}
}

// A failed redraw after a change must not mark the page current either: the
// next poll, with the version unchanged, redraws. Otherwise the page stays on
// the stale drawing until the next edit, and a restarted serve computes the
// same fingerprint, so it would never recover on its own.
func TestServePageLive_FailedRedrawRetries(t *testing.T) {
	r := runLivePollFailing(t, []any{"v1", "v2", "v2", "v2", "v2"}, []int{2})
	if r.Loads != 3 || r.Draws != 2 {
		t.Fatalf("loads=%d draws=%d (%+v), want the failed v2 redraw retried once: loads=3 draws=2", r.Loads, r.Draws, r)
	}
}
