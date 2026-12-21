// SPDX-License-Identifier: Apache-2.0

// Package hook parses a shell command the way the launch-guard hook does
// and matches deny rules against the resulting simple commands.
//
// Quotes are respected, so text inside a commit message or pull request
// body is never read as a command. Command substitutions ($( ), backticks,
// <( ) and >( )) are evaluated recursively. A leading env and NAME=value
// assignments are skipped. Semicolon, ampersand, pipe and newline separate
// commands.
//
// The PreToolUse command uses these decisions and records local audit events.
package hook
