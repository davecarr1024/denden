#!/usr/bin/env bash
# Keep existing commands and scheduled backups working.
exec "$(dirname "$0")/den.sh" "$@"
