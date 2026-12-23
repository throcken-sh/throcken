// SPDX-License-Identifier: Apache-2.0

// Package route decides which paid plan should take the next job.
//
// It is pure: the caller hands it a plan registry, a list of usage readings
// and a request, and gets back the plans in the order to try them with the
// reason every other plan was skipped. It reads no clock, no network and no
// provider. A reading is a line of JSON that any script can write, so the
// package works with every provider that can report a used percentage and a
// reset time. SPEC.md has the file formats and the rules.
package route
