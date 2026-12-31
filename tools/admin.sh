#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../web/admin"
pnpm install --frozen-lockfile
pnpm check
pnpm vite build --outDir ../../bin/admin --emptyOutDir
