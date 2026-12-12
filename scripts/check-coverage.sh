#!/usr/bin/env bash
set -euo pipefail

go tool cover -func="$1" | awk -v minimum="$2" '
  /^total:/ {
    found = 1
    coverage = $NF + 0
    printf "Statement coverage: %.1f%% (minimum %.1f%%)\n", coverage, minimum
    if (coverage < minimum) exit 1
  }
  END { if (!found) { print "Missing coverage total"; exit 1 } }
'
