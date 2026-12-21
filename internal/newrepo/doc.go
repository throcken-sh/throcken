// SPDX-License-Identifier: Apache-2.0

// Package newrepo runs offline new-repo conformance checks.
//
// The checks read the target repo's files and committed gate reports. They do
// not run the app, a simulator or a browser, so a PASS means the required
// checks, rules and evidence exist and agree, not that the behavior was
// observed. The observation stays in the repo's own gate.
//
// T-188 ports the gate check, T-189 the config-drift check and T-190 the
// mobile-history check. A later ticket adds keyboard-done.
package newrepo
