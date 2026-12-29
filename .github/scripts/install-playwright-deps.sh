#!/bin/sh
set -eu

locked_deps=$1
install_dir=$2
playwright_version=$(node -p "require(process.argv[1] + '/@playwright/test/package.json').version" "$locked_deps")
zxing_version=$(node -p "require(process.argv[1] + '/zxing-wasm/package.json').version" "$locked_deps")
pngjs_version=$(node -p "require(process.argv[1] + '/pngjs/package.json').version" "$locked_deps")
npm --prefix "$install_dir" install --no-save --package-lock=false --ignore-scripts --no-audit --no-fund \
  "@playwright/test@$playwright_version" "zxing-wasm@$zxing_version" "pngjs@$pngjs_version"
test -x "$install_dir/node_modules/.bin/playwright"
