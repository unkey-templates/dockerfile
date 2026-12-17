#!/usr/bin/env bash
# Smoke-test a running Pixelbox. Usage: ./scripts/docker-smoke.sh [base-url]
set -euo pipefail

base="${1:-http://127.0.0.1:8080}"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "waiting for ${base}/healthz"
ok=0
for _ in $(seq 1 40); do
  if curl -fsS "${base}/healthz" -o "${tmp}/health.json"; then
    ok=1
    break
  fi
  sleep 0.5
done
if [[ "$ok" != 1 ]]; then
  echo "healthz did not return 200" >&2
  exit 1
fi

python3 - "${tmp}/health.json" <<'PY'
import json, sys
body = json.load(open(sys.argv[1]))
assert body["status"] == "ok", body
assert body["service"] == "pixelbox", body
assert body["tools"]["cwebp"] is True, body
assert body["tools"]["dwebp"] is True, body
print("healthz", body)
PY

code="$(curl -sS -o "${tmp}/qr.png" -w '%{http_code}' \
  -H 'content-type: application/json' \
  -d '{"text":"pixelbox","format":"png","size":256}' \
  "${base}/v1/qr")"
if [[ "$code" != "200" ]]; then
  echo "qr status ${code}" >&2
  exit 1
fi
python3 - "${tmp}/qr.png" <<'PY'
import sys
data = open(sys.argv[1], "rb").read(8)
assert data.startswith(b"\x89PNG\r\n\x1a\n"), data
print("qr png ok")
PY

code="$(curl -sS -o "${tmp}/inspect.json" -w '%{http_code}' \
  -F "file=@web/sample.png;type=image/png" \
  "${base}/v1/images/inspect")"
if [[ "$code" != "200" ]]; then
  echo "inspect status ${code}" >&2
  cat "${tmp}/inspect.json" >&2 || true
  exit 1
fi
python3 - "${tmp}/inspect.json" <<'PY'
import json, sys
body = json.load(open(sys.argv[1]))
assert body["format"] == "png", body
assert body["width"] == 320 and body["height"] == 200, body
assert len(body["sha256"]) == 64, body
assert body["palette"], body
print("inspect", body["width"], body["height"], body["palette"])
PY

code="$(curl -sS -D "${tmp}/convert.hdr" -o "${tmp}/out.webp" -w '%{http_code}' \
  -F "file=@web/sample.png;type=image/png" \
  -F format=webp -F width=160 -F height=100 -F fit=inside -F quality=75 \
  "${base}/v1/images/convert")"
if [[ "$code" != "200" ]]; then
  echo "convert status ${code}" >&2
  exit 1
fi
grep -qi 'content-type: image/webp' "${tmp}/convert.hdr"
grep -qi 'x-image-width:' "${tmp}/convert.hdr"
grep -qi 'x-image-height:' "${tmp}/convert.hdr"
python3 - "${tmp}/out.webp" <<'PY'
import sys
data = open(sys.argv[1], "rb").read(12)
assert data[:4] == b"RIFF" and data[8:12] == b"WEBP", data
print("convert webp ok", data[:12])
PY

echo "smoke ok"
