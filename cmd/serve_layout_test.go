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
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The explorer's DOM-free functions (short labels, the adjacency index, the
// Focus rings, the label packer, the bundle map, and title search) live
// between these markers in assets/index.html so they can run outside a
// browser. The page has no build step (ADR 0006), so the tests run the
// embedded source as-is under node.
const (
	layoutBegin = "// layout:begin"
	layoutEnd   = "// layout:end"
)

// layoutSource returns the marked layout block from the embedded page.
func layoutSource(t *testing.T) string {
	t.Helper()
	page := string(indexHTML)
	i := strings.Index(page, layoutBegin)
	j := strings.Index(page, layoutEnd)
	if i < 0 || j < i {
		t.Fatalf("assets/index.html has no %q ... %q block", layoutBegin, layoutEnd)
	}
	return page[i:j]
}

// nodeBin finds node. Local runs without it skip, but CI must never skip
// quietly, so under CI a missing node fails the test.
func nodeBin(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("node not found on PATH; the layout test needs it in CI: %v", err)
		}
		t.Skip("node not on PATH; skipping the layout run")
	}
	return p
}

// runLayoutJS runs harness after the layout block under node. The harness
// reads its input as `input` and must print one JSON value, which is decoded
// into out.
func runLayoutJS(t *testing.T, harness string, input, out any) {
	t.Helper()
	node := nodeBin(t)
	dir := t.TempDir()
	spec, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	specPath := filepath.Join(dir, "input.json")
	if err := os.WriteFile(specPath, spec, 0o600); err != nil {
		t.Fatal(err)
	}
	src := layoutSource(t) + "\nconst input = JSON.parse(require('fs').readFileSync(process.argv[2], 'utf8'));\n" + harness
	script := filepath.Join(dir, "layout.js")
	if err := os.WriteFile(script, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(node, script, specPath)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node harness: %v\n%s", err, stderr.String())
	}
	if err := json.Unmarshal(stdout.Bytes(), out); err != nil {
		t.Fatalf("harness output %q: %v", stdout.String(), err)
	}
}

// The canvas label is the title cut at the first " — ", " (", or ": ", then
// truncated on a word boundary; a short title is drawn whole. The rule is
// deterministic, so a title always draws the same label.
func TestExplorer_ShortLabel(t *testing.T) {
	cases := map[string]string{
		"Least privilege & separation of duty — the cross-cutting authorization principle every access-control model serves (Saltzer & Schroeder 1975)": "Least privilege & separation…",
		"Release watch log — dated GKE, Google-led and Kubernetes-upstream releases":                                                                    "Release watch log",
		"Tannin":                         "Tannin",
		"Kubernetes (k8s) scheduling":    "Kubernetes",
		"OKF: the open knowledge format": "OKF",
		"A very long title with no separator anywhere in it at all": "A very long title with no…",
		"":                                      "",
		"Supercalifragilisticexpialidociouslyx": "Supercalifragilisticexpialido…",
	}
	var got map[string]string
	runLayoutJS(t, `const out = {}; for (const k of Object.keys(input)) out[k] = shortLabel(k); console.log(JSON.stringify(out));`, cases, &got)
	for in, want := range cases {
		if got[in] != want {
			t.Errorf("shortLabel(%q) = %q, want %q", in, got[in], want)
		}
		if n := len([]rune(got[in])); n > 36 {
			t.Errorf("shortLabel(%q) is %d runes, over the 36 cap", in, n)
		}
	}
}

// buildIndex's link counts reconcile: for every node, the distinct outbound
// and inbound neighbors with their multiplicities sum to the totals the
// reading pane shows, and the merged neighbor list marks each direction.
func TestExplorer_BuildIndexReconciles(t *testing.T) {
	// a->b x3, b->a, b->b (self), b->c; d orphan.
	payload := map[string]any{
		"p": []string{"a.md", "b.md", "c.md", "d.md"},
		"e": []int{0, 1, 1, 0, 1, 1, 1, 2},
		"m": []int{3, 1, 1, 1},
	}
	var got struct {
		Out, In, OutLinks, InLinks []int
		Nb                         [][2]int
	}
	runLayoutJS(t, `
const ix = buildIndex(input), r = { Out: [], In: [], OutLinks: [], InLinks: [], Nb: [] };
for (let i = 0; i < ix.n; i++) {
  r.Out.push(ix.outStart[i + 1] - ix.outStart[i]); r.In.push(ix.inStart[i + 1] - ix.inStart[i]);
  r.OutLinks.push(ix.outLinks[i]); r.InLinks.push(ix.inLinks[i]);
}
for (let k = ix.nbStart[1]; k < ix.nbStart[2]; k++) r.Nb.push([ix.nb[k], ix.nbDir[k]]);
console.log(JSON.stringify(r));`, payload, &got)
	eq := func(name string, a, b []int) {
		if !equalInts(a, b) {
			t.Errorf("%s = %v, want %v", name, a, b)
		}
	}
	eq("distinct out", got.Out, []int{1, 3, 0, 0})
	eq("distinct in", got.In, []int{1, 2, 1, 0})
	eq("out links", got.OutLinks, []int{3, 3, 0, 0})
	eq("in links", got.InLinks, []int{1, 4, 1, 0})
	// b's neighbors: a both ways, itself both ways, c links-to.
	want := [][2]int{{0, 3}, {1, 3}, {2, 1}}
	if len(got.Nb) != len(want) {
		t.Fatalf("b neighbors = %v, want %v", got.Nb, want)
	}
	for i := range want {
		if got.Nb[i] != want[i] {
			t.Errorf("b neighbors = %v, want %v", got.Nb, want)
		}
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ringsReport is what the rings harness prints.
type ringsReport struct {
	MinDist float64   `json:"minDist"`
	Rings   int       `json:"rings"`
	Outer   float64   `json:"outer"`
	X       []float64 `json:"x"`
	Y       []float64 `json:"y"`
}

const ringsHarness = `
const R = focusRings(input.count, { gap: input.gap, ringGap: input.gap, r0: 96 });
let md = Infinity;
for (let i = 0; i < input.count; i++) for (let j = i + 1; j < input.count; j++)
  md = Math.min(md, Math.hypot(R.x[i] - R.x[j], R.y[i] - R.y[j]));
console.log(JSON.stringify({ minDist: Number.isFinite(md) ? md : 1e9, rings: R.rings, outer: R.outer,
  x: Array.from(R.x), y: Array.from(R.y) }));
`

// The hub's 115 distinct neighbors split onto concentric rings so that, at
// default zoom, any two dots are at least 44px apart on touch (26px with a
// mouse), and the same count always yields the same positions.
func TestExplorer_FocusRingsKeepTouchSpacing(t *testing.T) {
	for _, gap := range []float64{44, 26} {
		var a, b ringsReport
		runLayoutJS(t, ringsHarness, map[string]any{"count": 115, "gap": gap}, &a)
		runLayoutJS(t, ringsHarness, map[string]any{"count": 115, "gap": gap}, &b)
		t.Logf("gap %.0f: %d rings, outer radius %.0f, min dot distance %.2f", gap, a.Rings, a.Outer, a.MinDist)
		if a.MinDist < gap-1e-3 {
			t.Errorf("gap %.0f: two dots are %.2fpx apart", gap, a.MinDist)
		}
		if a.Rings < 2 {
			t.Errorf("gap %.0f: 115 neighbors on %d ring; a dense ring must split", gap, a.Rings)
		}
		for i := range a.X {
			if a.X[i] != b.X[i] || a.Y[i] != b.Y[i] {
				t.Fatalf("gap %.0f: focusRings is not deterministic at %d", gap, i)
			}
		}
	}
	// A sparse node stays on one ring.
	var s ringsReport
	runLayoutJS(t, ringsHarness, map[string]any{"count": 6, "gap": 44.0}, &s)
	if s.Rings != 1 {
		t.Errorf("6 neighbors drew %d rings, want 1", s.Rings)
	}
}

// packReport is what the label harness prints: the candidates it offered and
// every label box the packer drew.
type packReport struct {
	Count  int       `json:"count"`
	Placed []box     `json:"placed"`
	Over   []bool    `json:"over"`
	Dots   []circle  `json:"dots"`
	Obst   []box     `json:"obst"`
	Segs   []float64 `json:"segs"`
}

type box struct{ X, Y, W, H float64 }
type circle struct{ X, Y, R float64 }

// packHarness lays out count neighbors around a focus at (cx, cy) of a W x H
// canvas (as the page does at default zoom), offers each a label sized like
// a real short label (about 6.6px a character plus padding), marks the spokes
// and the overlays, and runs packLabels. With over set it packs as the phone
// does, letting a label sit across a spoke on an opaque pill.
const packHarness = `
const W = input.w, H = input.h, cx = input.cx || W / 2, cy = input.cy || H / 2;
const R = focusRings(input.count, { gap: input.gap, ringGap: input.gap, r0: 96 });
const cands = [], segs = [], dots = [];
for (let k = 0; k < input.count; k++) {
  const x = cx + R.x[k], y = cy + R.y[k];
  segs.push(cx, cy, x, y);
  if (x < 0 || y < 0 || x > W || y > H) continue;
  const len = input.lens[k % input.lens.length];
  cands.push({ x, y, r: 6, w: Math.ceil(len * 6.6) + 8, h: 16, a: Math.atan2(R.y[k], R.x[k]), prio: input.count - k });
  dots.push({ X: x, Y: y, R: 6 });
}
const obst = input.obst || [];
const placed = packLabels(cands, { width: W, height: H, cell: 6, obstacles: obst.map(o => ({ x: o.X, y: o.Y, w: o.W, h: o.H })),
  segments: segs, overSegments: !!input.over });
console.log(JSON.stringify({ count: cands.length, dots, obst, segs,
  placed: placed.map(p => ({ X: p.x, Y: p.y, W: p.w, H: p.h })), over: placed.map(p => !!p.over) }));
`

// realLabelLens are the lengths of short labels from a real corpus's titles
// at the desktop cap (30): mostly 12-30 characters. phoneLabelLens are the
// same titles at the phone cap (20).
var (
	realLabelLens  = []int{30, 22, 17, 28, 30, 12, 25, 19, 30, 27, 14, 30, 21, 26, 18, 30, 23, 29, 16, 30}
	phoneLabelLens = []int{20, 20, 17, 20, 20, 12, 20, 19, 20, 20, 14, 20, 20, 20, 18, 20, 20, 20, 16, 20}
)

// stageObstacles are the overlays the desktop stage carries: trail, 2-hop
// toggle, legend, bundle map, and zoom buttons. phoneObstacles are the
// phone's: the trail row, the toggle-zoom-legend block, and the small map.
func stageObstacles(w, h float64) []box {
	return []box{
		{8, 8, 320, 52},
		{w - 110, 8, 102, 52},
		{w - 160, 60, 152, 96},
		{8, h - 166, 228, 158},
		{w - 60, h - 166, 52, 158},
	}
}

func phoneObstacles(w float64) []box {
	return []box{
		{4, 4, w - 8, 52},
		{4, 56, 250, 84},
		{w - 120, 56, 116, 84},
	}
}

func overlaps(a, b box) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

func boxHitsCircle(b box, c circle) bool {
	nx := math.Max(b.X, math.Min(c.X, b.X+b.W))
	ny := math.Max(b.Y, math.Min(c.Y, b.Y+b.H))
	return math.Hypot(nx-c.X, ny-c.Y) < c.R
}

// boxHitsSegment reports whether segment p-q passes through box b
// (Liang-Barsky clipping).
func boxHitsSegment(b box, px, py, qx, qy float64) bool {
	t0, t1 := 0.0, 1.0
	dx, dy := qx-px, qy-py
	for _, e := range [][2]float64{{-dx, px - b.X}, {dx, b.X + b.W - px}, {-dy, py - b.Y}, {dy, b.Y + b.H - py}} {
		p, q := e[0], e[1]
		if p == 0 {
			if q < 0 {
				return false
			}
			continue
		}
		r := q / p
		if p < 0 {
			t0 = math.Max(t0, r)
		} else {
			t1 = math.Min(t1, r)
		}
		if t0 > t1 {
			return false
		}
	}
	return true
}

// assertNoCollisions checks every drawn label box against every other label,
// every overlay, every dot, the canvas edge, and every spoke. A label the
// packer marked over (the phone's opaque pill) may sit across a spoke and
// nothing else.
func assertNoCollisions(t *testing.T, r packReport, w, h float64) {
	t.Helper()
	for i, a := range r.Placed {
		if a.X < 0 || a.Y < 0 || a.X+a.W > w || a.Y+a.H > h {
			t.Errorf("label %d %+v runs off the %gx%g canvas", i, a, w, h)
		}
		for j := i + 1; j < len(r.Placed); j++ {
			if overlaps(a, r.Placed[j]) {
				t.Errorf("labels %d %+v and %d %+v overlap", i, a, j, r.Placed[j])
			}
		}
		for _, o := range r.Obst {
			if overlaps(a, o) {
				t.Errorf("label %d %+v covers overlay %+v", i, a, o)
			}
		}
		for _, d := range r.Dots {
			if boxHitsCircle(a, d) {
				t.Errorf("label %d %+v covers dot %+v", i, a, d)
			}
		}
		if i < len(r.Over) && r.Over[i] {
			continue
		}
		for s := 0; s+3 < len(r.Segs); s += 4 {
			if boxHitsSegment(a, r.Segs[s], r.Segs[s+1], r.Segs[s+2], r.Segs[s+3]) {
				t.Errorf("label %d %+v crosses spoke %v", i, a, r.Segs[s:s+4])
				break
			}
		}
	}
}

// Positive control: the hub's 115 neighbors draw zero overlapping label
// boxes, and none covers an overlay, a dot, or (on the desktop) a spoke. On
// the phone's 390px stage, with the sheet half open, labels may cross spokes
// on opaque pills, but still never each other, a dot, or an overlay. The
// packer has to drop labels to manage it.
func TestExplorer_PackLabelsDenseRingNoOverlap(t *testing.T) {
	for _, c := range []struct {
		name      string
		w, h, gap float64
		cy        float64
		lens      []int
		obst      []box
		over      bool
	}{
		{name: "desktop", w: 580, h: 844, gap: 26, lens: realLabelLens, obst: stageObstacles(580, 844)},
		{name: "phone", w: 390, h: 360, gap: 44, cy: 236, lens: phoneLabelLens, obst: phoneObstacles(390), over: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var r packReport
			runLayoutJS(t, packHarness, map[string]any{"count": 115, "gap": c.gap, "w": c.w, "h": c.h, "cy": c.cy,
				"lens": c.lens, "obst": c.obst, "over": c.over}, &r)
			t.Logf("%s: %d labels offered, %d drawn", c.name, r.Count, len(r.Placed))
			assertNoCollisions(t, r, c.w, c.h)
			if len(r.Placed) == 0 {
				t.Error("packer drew no labels at all on the dense ring")
			}
			if len(r.Placed) >= r.Count {
				t.Errorf("packer drew all %d labels on a ring too dense for them; it is not checking collisions", r.Count)
			}
		})
	}
}

// Negative control: a sparse node (fewer than 8 neighbors) has room for
// every label, so the packer draws every one of them, clear of every spoke.
func TestExplorer_PackLabelsSparseDrawsEvery(t *testing.T) {
	for _, n := range []int{1, 3, 5, 7} {
		var r packReport
		runLayoutJS(t, packHarness, map[string]any{"count": n, "gap": 26.0, "w": 580.0, "h": 844.0,
			"lens": realLabelLens, "obst": stageObstacles(580, 844)}, &r)
		if len(r.Placed) != n {
			t.Errorf("%d neighbors: packer drew %d labels, want every one", n, len(r.Placed))
		}
		assertNoCollisions(t, r, 580, 844)
	}
}

// The bundle map tiles its box with one region per neighborhood, in order,
// with no gaps or overlaps, and each region's area proportional to its size.
func TestExplorer_AtlasLayoutTiles(t *testing.T) {
	sizes := []int{265, 120, 80, 40, 33, 20, 18, 9, 7, 4, 1, 1}
	var rects []box
	runLayoutJS(t, `console.log(JSON.stringify(atlasLayout(input, 220, 150).map(r => ({ X: r.x, Y: r.y, W: r.w, H: r.h }))));`, sizes, &rects)
	if len(rects) != len(sizes) {
		t.Fatalf("got %d regions for %d sizes", len(rects), len(sizes))
	}
	total, area := 0, 0.0
	for _, s := range sizes {
		total += s
	}
	for i, r := range rects {
		area += r.W * r.H
		want := float64(sizes[i]) / float64(total) * 220 * 150
		if math.Abs(r.W*r.H-want) > 0.5 {
			t.Errorf("region %d area %.2f, want %.2f", i, r.W*r.H, want)
		}
		if r.X < -1e-6 || r.Y < -1e-6 || r.X+r.W > 220+1e-6 || r.Y+r.H > 150+1e-6 {
			t.Errorf("region %d %+v leaves the box", i, r)
		}
		for j := i + 1; j < len(rects); j++ {
			a, b := r, rects[j]
			if a.X+1e-6 < b.X+b.W && b.X+1e-6 < a.X+a.W && a.Y+1e-6 < b.Y+b.H && b.Y+1e-6 < a.Y+a.H {
				t.Errorf("regions %d %+v and %d %+v overlap", i, a, j, b)
			}
		}
	}
	if math.Abs(area-220*150) > 1 {
		t.Errorf("regions cover %.1f of %d", area, 220*150)
	}
}

// Title search needs every word, ranks a title prefix above a word start
// above a match anywhere in the title above a path-only match, then by
// distinct neighbors.
func TestExplorer_SearchRank(t *testing.T) {
	in := map[string]any{
		"t": []string{"oak barrels", "tannin", "grape tannin structure", "acidity", "untannined", "notes"},
		"p": []string{"wine/oak.md", "wine/tannin.md", "grapes/structure.md", "wine/acidity.md", "x/untannined.md", "tannin/notes.md"},
		"d": []int{1, 2, 9, 3, 50, 4},
	}
	var got struct{ A, B, C []int }
	runLayoutJS(t, `
const lt = input.t.map(s => s.toLowerCase()), lp = input.p.map(s => s.toLowerCase());
console.log(JSON.stringify({ A: searchRank('tannin', lt, lp, input.d), B: searchRank('TANNIN grape', lt, lp, input.d), C: searchRank('  ', lt, lp, input.d) }));`, in, &got)
	if want := []int{1, 2, 4, 5}; !equalInts(got.A, want) {
		t.Errorf("tannin = %v, want %v (prefix, word start, inside, path only)", got.A, want)
	}
	if want := []int{2}; !equalInts(got.B, want) {
		t.Errorf("TANNIN grape = %v, want %v (every word must match)", got.B, want)
	}
	if len(got.C) != 0 {
		t.Errorf("blank query matched %v", got.C)
	}
}

// Titles are frontmatter text, and some carry Markdown inline-code markers
// ("`hermes backup` restore drill"). The page shows them without the
// backticks everywhere a title is drawn; any other character is kept
// verbatim, and an unpaired backtick is not a code span, so it stays.
func TestExplorer_PlainTitle(t *testing.T) {
	cases := map[string]string{
		"`hermes backup` restore drill": "hermes backup restore drill",
		"Run `a` then `b`":              "Run a then b",
		"Tannin":                        "Tannin",
		"Lone ` backtick":               "Lone ` backtick",
		"Keep <b> & \"quotes\"":         "Keep <b> & \"quotes\"",
	}
	var got map[string]string
	runLayoutJS(t, `const out = {}; for (const k of Object.keys(input)) out[k] = plainTitle(k); console.log(JSON.stringify(out));`, cases, &got)
	for in, want := range cases {
		if got[in] != want {
			t.Errorf("plainTitle(%q) = %q, want %q", in, got[in], want)
		}
	}
	var short string
	runLayoutJS(t, `console.log(JSON.stringify(shortLabel(input)));`, "`hermes backup` — restore drill", &short)
	if short != "hermes backup" {
		t.Errorf("shortLabel kept the code markers: %q", short)
	}
}

// A clipped summary ends on a word boundary with an ellipsis, never mid-word
// (a word cut short before the ellipsis); text that fits is returned whole.
func TestExplorer_ClipWords(t *testing.T) {
	long := "(1) PRINCIPLE: every subject gets the least authority its task needs, and duties split so no one actor completes a sensitive flow alone."
	var got struct{ A, B, C string }
	runLayoutJS(t, `console.log(JSON.stringify({ A: clipWords(input, 40), B: clipWords('Short text.', 40), C: clipWords('Supercalifragilisticexpialidocious', 10) }));`, long, &got)
	if got.A != "(1) PRINCIPLE: every subject gets the…" {
		t.Errorf("clipWords(long, 40) = %q", got.A)
	}
	if body := strings.TrimSuffix(got.A, "…"); !strings.HasPrefix(long, body) || long[len(body)] != ' ' {
		t.Errorf("clipWords cut mid-word: %q", got.A)
	}
	if got.B != "Short text." {
		t.Errorf("clipWords kept short text as %q", got.B)
	}
	if got.C != "Supercali…" {
		t.Errorf("clipWords on one long word = %q", got.C)
	}
}

// fitWords fits a title into the lines a chip or outline row has room for,
// cut on a word boundary the way shortLabel and clipWords cut, with no
// trailing comma, semicolon, or colon before the ellipsis. The harness
// measures one unit per character, so widths read as character counts.
func TestExplorer_FitWords(t *testing.T) {
	const long = "Least privilege & separation of duty, the cross-cutting authorization principle every model serves"
	var got struct {
		Long, Comma, Short, Exact, OneLine, Word, Empty, Elided string
	}
	runLayoutJS(t, `const m = s => s.length;
console.log(JSON.stringify({
  Long: fitWords(input, 30, 2, m),
  Comma: fitWords('Workspace data, enclosure, and the rest of it', 16, 1, m),
  Short: fitWords('Tannin', 30, 2, m),
  Exact: fitWords('Release watch log', 17, 1, m),
  OneLine: fitWords(input, 30, 1, m),
  Word: fitWords('Supercalifragilisticexpialidocious', 10, 1, m),
  Empty: fitWords('', 30, 2, m),
  Elided: fitWords('Least privilege & separation\u2026', 22, 1, m),
}));`, long, &got)

	// Positive control: a long title is cut on a word boundary, inside the
	// room it has, with an ellipsis.
	for name, s := range map[string]string{"Long": got.Long, "OneLine": got.OneLine} {
		body, ok := strings.CutSuffix(s, "…")
		if !ok {
			t.Errorf("%s: fitWords(long) = %q, want a trailing ellipsis", name, s)
			continue
		}
		if !strings.HasPrefix(long, body) || (long[len(body)] != ' ' && long[len(body)] != ',') {
			t.Errorf("%s: fitWords cut mid-word: %q", name, s)
		}
	}
	if got.Long != "Least privilege & separation of duty, the cross-cutting…" {
		t.Errorf("fitWords(long, 30, 2) = %q", got.Long)
	}
	if got.OneLine != "Least privilege & separation…" {
		t.Errorf("fitWords(long, 30, 1) = %q", got.OneLine)
	}
	// A trailing ",;:" never sits before the ellipsis.
	if got.Comma != "Workspace data…" {
		t.Errorf("fitWords kept the trailing comma: %q", got.Comma)
	}
	// Negative control: a title that fits is returned untouched, even when it
	// fills the line exactly.
	if got.Short != "Tannin" {
		t.Errorf("fitWords changed a short title: %q", got.Short)
	}
	if got.Exact != "Release watch log" {
		t.Errorf("fitWords changed a title that fits exactly: %q", got.Exact)
	}
	if got.Empty != "" {
		t.Errorf("fitWords(\"\") = %q", got.Empty)
	}
	// One word wider than the room is cut at the room, as clipWords does.
	if got.Word != "Supercali…" {
		t.Errorf("fitWords on one long word = %q", got.Word)
	}
	// A short label that already ends in an ellipsis is cut again on a word
	// boundary, never left with two.
	if got.Elided != "Least privilege…" {
		t.Errorf("fitWords on an elided label = %q", got.Elided)
	}
}

// The outline's paging button says how many more it adds and how many are
// already shown, so "Show 115 more" never reads as if nothing is visible.
func TestExplorer_MoreLabel(t *testing.T) {
	var got []string
	runLayoutJS(t, `console.log(JSON.stringify(input.map(a => moreLabel(a[0], a[1], a[2]))));`,
		[][3]int{{150, 265, 150}, {150, 1000, 150}, {300, 1000, 150}}, &got)
	want := []string{"Show 115 more · 150 of 265 shown", "Show 150 more · 150 of 1,000 shown", "Show 150 more · 300 of 1,000 shown"}
	for k := range want {
		if got[k] != want[k] {
			t.Errorf("moreLabel case %d = %q, want %q", k, got[k], want[k])
		}
	}
}

// The outline's sort orders the chapters as well as the notes in them, so the
// pressed button always matches the order on screen: "links" puts the
// neighborhood with the most links first, "az" sorts by name; the bundle
// root sorts first under both, ties break by name.
func TestExplorer_ChapterOrderFollowsSort(t *testing.T) {
	in := map[string]any{"names": []string{"wine", "", "grapes", "atlas", "zeta"}, "links": []int{10, 3, 50, 10, 99}}
	var got struct{ L, A []int }
	runLayoutJS(t, `console.log(JSON.stringify({ L: chapterOrder(input.names, input.links, 'links'), A: chapterOrder(input.names, input.links, 'az') }));`, in, &got)
	if want := []int{1, 4, 2, 3, 0}; !equalInts(got.L, want) {
		t.Errorf("links order = %v, want %v", got.L, want)
	}
	if want := []int{1, 3, 2, 0, 4}; !equalInts(got.A, want) {
		t.Errorf("az order = %v, want %v", got.A, want)
	}
}
