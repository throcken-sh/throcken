// SPDX-License-Identifier: Apache-2.0

// Publish the repository installer with the current GitHub release origin.
// The executable and release archive names stay compatible with existing tags.
import installer from '../../../install.sh?raw';

export function GET() {
  return new Response(installer.replaceAll('throcken-sh/throcken', 'throcken-sh/throcken'), {
    headers: { 'Content-Type': 'text/plain; charset=utf-8' },
  });
}
