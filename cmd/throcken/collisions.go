// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"strings"

	"github.com/throcken-sh/throcken/internal/comb"
)

// Wording for a case collision, shared by throcken status and throcken doctor.
const (
	collisionImpact = "they are one directory on macOS and Windows"
	collisionFix    = "release one, or ask the first login in gate.approvers to clear it with throcken force-release"
)

// collisionPair names the two claims of one collision.
func collisionPair(c comb.CaseCollision) string {
	return fmt.Sprintf("%s %s and %s %s differ only in letter case", c.TicketA, c.DirA, c.TicketB, c.DirB)
}

// collisionWarning is the warning line for one collision, without indent:
// `throcken status` prints it under its claims table and `throcken hives status`
// under each hive's claims.
func collisionWarning(c comb.CaseCollision) string {
	return fmt.Sprintf("warning: %s; %s. %s.", collisionPair(c), collisionImpact, strings.ToUpper(collisionFix[:1])+collisionFix[1:])
}
