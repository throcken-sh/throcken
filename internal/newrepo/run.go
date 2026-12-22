// SPDX-License-Identifier: Apache-2.0

package newrepo

import "path/filepath"

// Run executes the enabled checks against root. The gate check is T-188, config-drift is T-189 and mobile-history is T-190 and keyboard-done is T-191.
func Run(root string, release bool, cfg Config) []Result {
	root = filepath.Clean(root)
	var out []Result
	if cfg.Gate.Enabled {
		out = append(out, checkGate(root, release, cfg))
	}
	if cfg.Drift.Enabled {
		out = append(out, checkConfigDrift(root, release, cfg))
	}
	desktop, why := desktopApp(root, cfg)
	if cfg.History.Enabled {
		if desktop {
			out = append(out, desktopNA("mobile-history", why))
		} else {
			out = append(out, checkMobileHistory(root, release, cfg))
		}
	}
	if cfg.Keyboard.Enabled {
		if desktop {
			out = append(out, desktopNA("keyboard-done", why))
		} else {
			out = append(out, checkKeyboardDone(root, release, cfg))
		}
	}
	return out
}

// Failed reports whether results should fail the process. UNKNOWN fails
// only in release mode. Advisory configs never fail.
func Failed(results []Result, release, enforce bool) bool {
	if !enforce {
		return false
	}
	for _, r := range results {
		if r.Status == "FAIL" || (release && r.Status == "UNKNOWN") {
			return true
		}
	}
	return false
}
