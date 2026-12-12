#!/bin/bash
set -euo pipefail

# Finder does not inherit Homebrew's PATH.
export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"
if ! command -v brew >/dev/null || ! brew list --versions gtk+3 >/dev/null 2>&1; then
  /usr/bin/osascript -e 'display alert "GTK 3 is required" message "Install Homebrew from brew.sh, then run: brew install gtk+3" as critical'
  exit 1
fi
exec "$(dirname "$0")/freemegb" "$@"
