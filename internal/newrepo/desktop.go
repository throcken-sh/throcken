// SPDX-License-Identifier: Apache-2.0

package newrepo

import (
	"path/filepath"
	"strings"
)

// defaultExcludes are top-level directories that hold design mockups and
// documentation, not the app. The history and keyboard checks do not read
// them as source.
var defaultExcludes = []string{"design", "docs"}

// desktopDeps are package.json dependencies that mean a desktop shell.
var desktopDeps = []string{"electron", "electron-builder", "electron-vite", "@tauri-apps/api", "@tauri-apps/cli"}

// sourceExcludes is the directories the source scans skip.
func (c Config) sourceExcludes() []string {
	out := append([]string{}, defaultExcludes...)
	for _, d := range c.Exclude {
		out = append(out, filepath.ToSlash(filepath.Clean(d)))
	}
	return out
}

// desktopApp reports whether the repo is a desktop app and why. The config
// wins. Otherwise a desktop shell dependency or a src-tauri directory marks
// one, unless the repo also has an ios or android shell, which makes it a
// mobile app that ships a desktop build.
func desktopApp(root string, cfg Config) (bool, string) {
	if cfg.Desktop != nil {
		if *cfg.Desktop {
			return true, "newrepo.desktop is true"
		}
		return false, ""
	}
	pl := detectPlatforms(root)
	if pl.ios || pl.android {
		return false, ""
	}
	pkg := loadPackage(root)
	for _, d := range desktopDeps {
		if _, ok := pkg.Deps[d]; ok {
			return true, "package.json depends on " + d
		}
	}
	if isDir(filepath.Join(root, "src-tauri")) {
		return true, "src-tauri directory"
	}
	return false, ""
}

func desktopNA(name, why string) Result {
	return result(name, "NA", "desktop app ("+strings.TrimSpace(why)+"): this check is for web and mobile apps")
}
