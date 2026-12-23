// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"

	"github.com/throcken-sh/throcken/internal/telemetry"
)

// runTelemetry implements `throcken telemetry`. The logic lives in
// telemetry.RunShow so it can be tested.
func runTelemetry(args []string, stdout, stderr io.Writer) int {
	return telemetry.RunShow(args, ".", version, stdout, stderr)
}
