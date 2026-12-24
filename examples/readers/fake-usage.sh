#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
# A stand-in for a vendor's usage command. It prints the kind of text such a
# command prints, with fixed numbers, so the example reader has something to
# read. No real tool prints exactly this.
cat <<'TEXT'
Account: demo
Weekly limit: 37% used
Resets in: 52 hours
TEXT
