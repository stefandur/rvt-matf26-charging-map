#!/bin/sh
# Postavlja i pokreće celu aplikaciju, od nule: build Lambdi, MiniStack, tabele, Lambde, API, raspored osvežavanja,
# prvo preuzimanje podataka sa Open Charge Map-a i stranicu u S3 bucket-u.
#
#   ./start.sh
#
# Isto se radi i posle `docker compose down` (MiniStack sve čuva samo u memoriji).
set -eu
cd "$(dirname "$0")"

if [ ! -f .env ]; then
  echo "Nema .env fajla. Napravite ga iz šablona i upišite svoj OCM API ključ:" >&2
  echo "  cp .env.example .env" >&2
  exit 1
fi
if ! grep -Eq '^OCM_API_KEY=.+' .env || grep -Eq '^OCM_API_KEY=your-key-here' .env; then
  echo "U .env nije upisan OCM API ključ: OCM_API_KEY=<vaš ključ sa openchargemap.org>" >&2
  exit 1
fi

if ! command -v go >/dev/null 2>&1; then
  echo "Nema Go-a. Lambde su u Go-u: instalirajte Go 1.26 ili noviji sa https://go.dev/dl/" >&2
  exit 1
fi

echo "==> Build Lambdi (Go): .build/<ime>.zip"
go run ./scripts/build

echo "==> MiniStack (localhost:4566) i StackDeck (localhost:4577)"
docker compose up -d --wait

# npm install samo kad treba: kad node_modules ne postoji ili je package-lock.json noviji od njega.
if [ ! node_modules/.package-lock.json -nt package-lock.json ]; then
  echo "==> npm paketi"
  ./bin/npm install --no-audit --no-fund
fi

echo "==> Deploy, prvo preuzimanje podataka sa OCM-a, postavljanje stranice"
./bin/npm run setup

echo
echo "StackDeck (tabele, Lambde, logovi): http://localhost:4577"
