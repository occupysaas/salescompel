#!/usr/bin/env bash
# Installs Playwright's Chromium for the acceptance groups. The runner image
# already holds the libraries it needs, so apt, which has taken up to 20
# minutes, runs only if the browser does not launch.
set -euo pipefail
cd "$(dirname "$0")/.."
launches() {
  (cd web && node -e '
    const { chromium } = require("playwright");
    (async () => {
      // The headless shell runs the specs, the full browser the preflight.
      for (const executablePath of [undefined, chromium.executablePath()])
        await (await chromium.launch({ executablePath })).close();
    })().catch((e) => { console.error(String(e)); process.exit(1); });
  ')
}
if npm --prefix web exec -- playwright install chromium && launches; then
  exit 0
fi
echo "Chromium did not launch; installing its system packages" >&2
for i in 1 2; do
  npm --prefix web exec -- playwright install --with-deps chromium && break
  if [ "$i" = 2 ]; then exit 1; fi
  sleep "${RETRY_SECONDS:-30}"
done
launches
