#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
# An example reader for `throcken usage read`.
#
#   reader.sh PLAN [USAGE-COMMAND [ARG]...]
#
# It runs a usage command, picks the used percentage and the hours to the
# reset out of its text, and prints one reading line for PLAN. With no usage
# command it runs the fake one next to this script.
#
# A reader prints exactly one line on stdout and exits 0, or prints nothing
# useful and exits non-zero. This one exits 1 when it cannot find both
# numbers, which is what happens the day a vendor changes its output.
set -eu

plan=${1:?usage: reader.sh PLAN [USAGE-COMMAND [ARG]...]}
shift
if [ "$#" -eq 0 ]; then
  set -- "$(dirname "$0")/fake-usage.sh"
fi

text=$("$@")
used=$(printf '%s\n' "$text" | sed -n 's/^Weekly limit: \([0-9][0-9.]*\)% used$/\1/p')
hours=$(printf '%s\n' "$text" | sed -n 's/^Resets in: \([0-9][0-9]*\) hours$/\1/p')
case "$used:$hours" in
  *:|:*) echo "reader.sh: the usage text has no weekly figure or no reset" >&2; exit 1 ;;
esac

now=$(date +%s)
printf '{"plan":"%s","at":%s,"windows":{"weekly":{"used":%s,"reset":%s}}}\n' \
  "$plan" "$now" "$used" "$((now + hours * 3600))"
