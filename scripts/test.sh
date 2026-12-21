#!/bin/bash

# Fail on error
set -euo pipefail

# The default go test command output sucks,
# so we use gotestsum to show it in nicer format
#
# You can run a single package test by replacing ./src/... with the package you want to test:
# go test -v ./src/vips/
# go run -mod=mod gotest.tools/gotestsum@v1.12.2 -- -cover -v ./src/vips/
# go run -mod=mod gotest.tools/gotestsum@v1.12.2 tool slowest -- -v ./src/...
echo "Running install script tests..."
bash "$(dirname "${BASH_SOURCE[0]}")/test-install.sh"

echo "Running sign script tests..."
bash "$(dirname "${BASH_SOURCE[0]}")/test-sign.sh"

echo "Running tests..."
go run -mod=mod gotest.tools/gotestsum@v1.13.0 -- -cover -v ./src/... -timeout=120s