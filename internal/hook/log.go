// SPDX-License-Identifier: Apache-2.0

package hook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Record omits command text because arguments can contain credentials.
func Record(file, action, rule string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(map[string]any{"ts": time.Now().Unix(), "action": action, "rule": rule})
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}
