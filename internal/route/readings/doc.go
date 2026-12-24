// SPDX-License-Identifier: Apache-2.0

// Package readings keeps the readings file that internal/route decides
// from. It runs a plan's reader command, takes exactly one valid reading
// line from it, appends readings to the file under a lock and drops lines
// older than Keep.
//
// It knows no provider. A reader is any command the user names in their own
// plan file that prints one reading line. It is run without a shell, with no
// stdin and with the environment of the caller, nothing added. What it
// prints is never passed on, except the first MaxExcerpt bytes of a line
// that was not a valid reading.
package readings
