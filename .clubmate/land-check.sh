#!/bin/bash
set -euo pipefail
scripts/check-private.sh
go vet -trimpath ./...
