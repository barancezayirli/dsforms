#!/usr/bin/env bash
# Refuses a release whose installs would send their usage data to an address that nobody has.
#   scripts/release-address.sh [FILE]   FILE is internal/weekly/weekly.go where it isn't named
set -euo pipefail

file=${1:-"$(dirname "$0")/../internal/weekly/weekly.go"}
address=$(sed -nE 's|^const Address = "https://([^"]*)".*$|\1|p' "$file")
host=${address%%/*}
host=${host%%:*}
host=$(printf '%s' "${host%.}" | tr '[:upper:]' '[:lower:]')

case "$host" in
  "" | *[[:space:]]*) echo "::error::$file does not say in one line 'const Address = \"https://…\"' where usage data goes." ;;
  *.invalid | invalid) echo "::error::Usage data goes to $host, which nobody has. Set Address in internal/weekly/weekly.go before a release." ;;
  *) exit 0 ;;
esac
exit 1
