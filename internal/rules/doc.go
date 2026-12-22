// SPDX-License-Identifier: Apache-2.0

// Package rules loads, merges and validates the Harness rules registry.
// See SPEC.md for the layer order and diagnostic codes. The editor schema
// describes the format. Load checks fields individually so a type error
// does not suppress unrelated findings.
package rules
