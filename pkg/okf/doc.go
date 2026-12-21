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

// Package okf reads Open Knowledge Format bundles the way okfctl does. It
// loads a bundle and checks it against the spec floor. It also lints it for
// curation problems, builds the analyze report, derives the link graph, and
// searches it. Each function calls the code under the okfctl command of the
// same name, and you get back what that command prints.
//
// The OKF specification is at
// https://github.com/open-knowledge-format/open-knowledge-format/blob/main/SPEC.md.
//
// # Read-only
//
// Nothing in this package writes. It has no function to create, move, edit,
// or delete a node, and none to rebuild index.md or add to log.md. okfctl
// checks invariants around each of those writes, so to change a bundle from a
// program, run okfctl.
//
// # Stability
//
// okfctl is at v0, and this package follows its release tags. Within a v0
// minor series (v0.18.x), nothing exported here changes. A later minor
// release (v0.19.0) may add functions, types, fields, and methods. It may
// remove or change one only after a release in which it was marked
// Deprecated, and its notes say so. The committed file pkg/okf/api.txt lists
// the whole exported surface, down to each field of each type, and the
// package's tests fail when the package and that file differ. Any change to
// the API shows up as a diff to it. ADR 0010 in the repository has this
// promise and what v1 will change.
//
// Fields have the json tags okfctl prints them under. Marshal a value with
// encoding/json and you get the data member of the matching okfctl --format json
// output.
package okf
