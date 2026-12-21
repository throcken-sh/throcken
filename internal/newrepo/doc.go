// SPDX-License-Identifier: Apache-2.0

// Package newrepo runs offline new-repo conformance checks.
//
// The checks read the target repo's files and committed gate reports. They do
// not run the app, a simulator or a browser, so a PASS means the required
// checks, rules and evidence exist and agree, not that the behavior was
// observed. The observation stays in the repo's own gate.
//
// T-188 ports the gate check and T-189 the config-drift check. Later tickets
// add mobile-history and keyboard-done.
package newrepo
