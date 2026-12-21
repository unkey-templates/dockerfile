# Pixelbox

![Pixelbox playground showing inspect, convert, and a QR code](docs/screenshot.png)

**Live demo:** [https://dockerfile-web-grok-bot.unkey.app](https://dockerfile-web-grok-bot.unkey.app) ([API reference](https://dockerfile-web-grok-bot.unkey.app/docs))

Pixelbox inspects an image, resizes it to PNG, JPEG, or WebP, and draws a PNG or SVG QR code. The playground at `/` calls the same routes as the API. The service is a static Go 1.27 binary. WebP encode and decode go through `cwebp` and `dwebp` from `libwebp-tools`, which is why the runtime image is a custom multi-stage Dockerfile instead of an automatic Go build.

Fork it when you need a compiled binary and native OS packages in one image: a non-root Alpine runtime, a built-in health check, and an OpenAPI document the Unkey gateway can validate.

- `GET /` is the playground (light and dark)
- `GET /healthz` returns 200 only when `cwebp` and `dwebp` are both on `PATH`
- OpenAPI 3.1 at `/openapi.json`, Scalar reference at `/docs`
- `POST /v1/images/inspect` reports format, dimensions, SHA-256, and a 5-color palette
- `POST /v1/images/convert` resizes and encodes PNG, JPEG, or WebP
- `POST /v1/qr` returns a crisp PNG or SVG QR code
- RFC 9457 `application/problem+json` errors, with `X-Request-Id` on every response
- JSON logs for method, path, status, and duration

## Why a Dockerfile

Automatic detection on Unkey builds a Go module from `go.mod`. That produces a binary. It does not install `libwebp-tools`, so WebP routes would have nothing to call.

This repository builds in two stages:

1. `golang:1.27.5-alpine` downloads modules, then builds a static binary with `CGO_ENABLED=0`, `-trimpath`, and `-ldflags="-s -w"`.
2. `alpine:3.25.1` installs `ca-certificates`, `tzdata`, and `libwebp-tools`, copies the binary, and runs it as `appuser` (uid 10001). The Dockerfile does not install curl or a standalone wget. `HEALTHCHECK` runs `/app/pixelbox -healthcheck`, which GETs `/healthz` on `127.0.0.1:$PORT` and succeeds only when both tools are present. Alpine's BusyBox image still ships a small wget applet. The health check does not use it.

The process listens on `0.0.0.0:$PORT` (default `8080`) and shuts down on `SIGINT` and `SIGTERM`. Uploads are capped at 10 MB. Decoded images are capped at 8192 pixels per side and 20,000,000 pixels.

A Dockerfile in the repository is not selected for you. Set the Dockerfile path to `Dockerfile` on the environment, or Unkey keeps using automatic detection.

## API

| Method | Path | What it does |
| --- | --- | --- |
| GET | `/` | Playground. |
| GET | `/healthz` | `{"status":"ok","service":"pixelbox","tools":{"cwebp":true,"dwebp":true}}` when both tools are installed. `503` and `"status":"degraded"` when one is missing. |
| GET | `/openapi.json` | OpenAPI 3.1 document. |
| GET | `/docs` | Scalar reference for that document. |
| GET | `/sample.png` | Built-in PNG used by the playground. |
| POST | `/v1/images/inspect` | Multipart field `file`, or a raw `image/png`, `image/jpeg`, `image/webp`, or `image/gif` body. |
| POST | `/v1/images/convert` | Multipart `file` plus optional `format` (`png`, `jpeg`, `webp`), `width`, `height`, `fit` (`contain`, `cover`, `inside`), and `quality` (1-100). |
| POST | `/v1/qr` | JSON `{"text","format","size","fg","bg"}`. |

`fit=inside` scales down so the image fits in the box and never upscales. If you pass only one side, the other stays proportional. `fit=contain` fits inside the box, upscales when the source is smaller, and pads to the exact width and height (white for JPEG, transparent otherwise). `fit=cover` fills the box and crops the center. `contain` and `cover` need both `width` and `height`. Quality applies to JPEG and WebP. PNG is lossless. GIF input is inspected as the first frame and converts to PNG unless you pick JPEG or WebP.

Convert responses set `Content-Type`, `X-Image-Width`, `X-Image-Height`, `X-Original-Bytes`, `X-Output-Bytes`, and `X-Processing-Ms`.

QR `text` is required and at most 2048 characters. `format` is `png` (default) or `svg`. `size` defaults to 256 and must be from 128 to 1024. `fg` and `bg` are `#RGB` or `#RRGGBB` (default `#111111` on `#ffffff`).

Errors use `application/problem+json` with `type`, `title`, `status`, `detail`, and `instance`. The types are listed in [docs/problems.md](docs/problems.md).

```bash
curl -s http://127.0.0.1:8080/healthz
```

```bash
curl -s -F file=@web/sample.png http://127.0.0.1:8080/v1/images/inspect
```

```bash
curl -s -D - -o out.webp \
  -F file=@web/sample.png \
  -F format=webp \
  -F width=320 \
  -F height=200 \
  -F fit=inside \
  -F quality=80 \
  http://127.0.0.1:8080/v1/images/convert
```

```bash
curl -s -D - -o qr.png \
  -H 'content-type: application/json' \
  -d '{"text":"https://unkey.com","format":"png","size":256,"fg":"#111111","bg":"#ffffff"}' \
  http://127.0.0.1:8080/v1/qr
```

## Deploy to Unkey

You need an Unkey workspace with a Compute plan.

[Fork this repository](https://github.com/unkey-templates/dockerfile/fork), then in the [Unkey dashboard](https://app.unkey.com) create a project and connect the fork to an app. Under **App settings** > **Build**, set the Dockerfile path to `Dockerfile` for production and preview. The root directory stays `.`, which is the build context. Leave the start command empty so the image entrypoint (`/app/pixelbox`) is what runs.

Unkey sets `PORT` to the environment port, 8080 by default, and that value overrides `ENV PORT` from the image. Pixelbox reads `PORT` and binds `0.0.0.0`. On shutdown Unkey sends `SIGTERM`. The process stops accepting new requests and drains in-flight work.

Point the health check at `GET /healthz` and the gateway OpenAPI path at `/openapi.json`. The Docker `HEALTHCHECK` instruction is for local `docker run` and other engines that honor it. Unkey probes the HTTP path you configure.

With [Unkey CLI](https://www.unkey.com/docs/platform/cli/install) 2.1.1:

```bash
npm install -g unkey@2.1.1
unkey login

unkey github install

unkey apps create --project <project> --name web --slug web \
  --git='{"repository":"<owner>/<repo>","defaultBranch":"main"}'

unkey environments settings update --project <project> --app web --environment production \
  --dockerfile=Dockerfile \
  --root-directory=. \
  --port=8080 \
  --healthcheck='{"method":"GET","path":"/healthz"}' \
  --openapi-spec-path=/openapi.json

unkey environments settings update --project <project> --app web --environment preview \
  --dockerfile=Dockerfile \
  --root-directory=. \
  --port=8080 \
  --healthcheck='{"method":"GET","path":"/healthz"}' \
  --openapi-spec-path=/openapi.json

unkey deployments create --project <project> --app web --environment production
```

When the deployment reaches `ready`, the deployment page shows the `unkey.app` domain. Every push to `main` ships to production, and every other branch gets a preview deployment.

### Key auth and rate limits on /v1/

`/`, `/healthz`, `/openapi.json`, `/docs`, `/sample.png`, and `/favicon.svg` stay public. Unkey Gateway can require an API key and enforce rate limits on `/v1/` with zero app code. Pixelbox does not store API keys, does not verify `Authorization`, and does not count requests.

Invalid, missing, or rate-limited keys are rejected with 401, 403, or 429 before the process sees them. Create a keyspace and a key, then attach one policy that checks the key and applies a per-key limit of 60 requests per minute. `credits` is 0 so a successful check does not spend credits. The CLI still calls a keyspace an API. Use the id the create command prints (a keyspace id such as `ks_...`) as `--api-id` and in the policy.

```bash
unkey apis create --name="Pixelbox"

unkey keys create --api-id=<keyspace id> --name="Demo" --external-id=user_123
```

```bash
POLICY='[{"name":"Key auth and limit for /v1","enabled":true,"match":[{"path":{"path":{"prefix":"/v1/"}}}],"keyauth":{"keyspaces":["<keyspace id>"],"locations":[{"bearer":{}}],"credits":0,"ratelimits":[{"name":"requests","limit":60,"duration":60000}]}}]'

unkey gateway policies set --project <project> --app web --environment production --policies "$POLICY"
unkey gateway policies set --project <project> --app web --environment preview --policies "$POLICY"

unkey deployments create --project <project> --app web --environment production
```

Callers send `Authorization: Bearer` and the Unkey API key. A policy change applies on the next deployment.

A separate rate limit policy can cap by client IP, header, or path, still with no code in this app. Per-key limits belong on the key auth policy, as above. Anything that reaches the process directly (local `go run`, `docker run`, or private traffic that skips the gateway) is not filtered, because this app does not implement its own check.

## Run it locally

Needs Go 1.27. WebP also needs `cwebp` and `dwebp` on `PATH`.

```bash
# Debian or Ubuntu
sudo apt-get install webp

# Alpine
apk add libwebp-tools

# macOS
brew install webp
```

```bash
go run ./cmd/pixelbox
```

Open http://127.0.0.1:8080

Without the WebP tools, PNG, JPEG, GIF, and QR still work. `/healthz` returns 503, and WebP inspect or convert returns 503.

The image path:

```bash
docker build -t pixelbox .
docker run --rm -p 8080:8080 pixelbox
```

Or `docker compose up --build`. To bind another port:

```bash
docker run --rm -e PORT=9090 -p 9090:9090 pixelbox
```

The same checks CI runs:

```bash
go vet ./...
go test -race -v ./...
docker build -t pixelbox:ci .
docker run -d --name pixelbox -p 8080:8080 pixelbox:ci
./scripts/docker-smoke.sh http://127.0.0.1:8080
docker rm -f pixelbox
```

`./scripts/docker-smoke.sh` waits for `/healthz` to report both tools, posts a QR code and checks for a PNG, inspects `web/sample.png`, and converts that sample to WebP.

## Environment variables

| Variable | What it does | Default |
| --- | --- | --- |
| `PORT` | Port the HTTP server binds on `0.0.0.0`. Unkey sets this and it overrides the image `ENV`. | `8080` |
| `LOG_LEVEL` | `debug`, `info`, `warn`, or `error`. | `info` |
| `UNKEY_REGION` | Region shown in the playground footer. Set by Unkey. | `local` |
| `UNKEY_DEPLOYMENT_ID` | Deployment id shown in the footer when set. Set by Unkey. | unset |

Add variables per environment in the dashboard under **App settings** > **Environments**, or with `unkey environments variables`.

## Project structure

```text
.
├── cmd/pixelbox/main.go       # listens on 0.0.0.0:$PORT, -healthcheck, SIGTERM
├── internal/media/            # inspect, resize, cwebp/dwebp
├── internal/qrgen/            # PNG and SVG QR codes
├── internal/server/           # routes, RFC 9457 errors, OpenAPI handler
├── internal/problem/          # application/problem+json
├── web/                       # playground, Scalar shell, sample PNG, openapi.json
├── Dockerfile                 # multi-stage static binary + libwebp-tools
├── scripts/docker-smoke.sh
└── .github/workflows/ci.yml
```

## For coding agents

Start with [unkey.com/agents](https://unkey.com/agents) for how to connect to Unkey over MCP or the CLI. Everything below runs without an Unkey credential unless it says otherwise.

**Set up and check the code.** Run from the repository root. `cwebp` and `dwebp` must be on `PATH` if you want the WebP tests to run instead of skip. Every command must exit 0.

```bash
go vet ./...
go test -race ./...
```

**Check the image the way Unkey builds it.** The Dockerfile path has to be `Dockerfile`. Do not add a second build path that drops `libwebp-tools`.

```bash
docker build -t pixelbox:ci .
docker run -d --name pixelbox -p 8080:8080 pixelbox:ci
./scripts/docker-smoke.sh http://127.0.0.1:8080
docker rm -f pixelbox
```

**Do not add an API key table, a custom API key check, or a rate limiter.** Unkey Gateway verifies keys and enforces limits in front of `/v1/`. This app stays unaware of keys.

**Deploy.** Needs Unkey CLI 2.1.1 and a CLI session from `unkey login`. The login is OAuth in the browser, so a human has to approve it: run `unkey login --no-browser`, hand them the printed URL, and wait for `Signed in.`. Then confirm the workspace before you deploy:

```bash
unkey whoami
unkey workspace list    # if you have more than one, pick it with: unkey workspace switch <workspace-id>
```

Then connect the repo, set the Dockerfile, health check, and OpenAPI path on production and preview, and deploy:

```bash
unkey github install

unkey apps create --project <project> --name web --slug web \
  --git='{"repository":"<owner>/<repo>","defaultBranch":"main"}'

unkey environments settings update --project <project> --app web --environment production \
  --dockerfile=Dockerfile \
  --root-directory=. \
  --port=8080 \
  --healthcheck='{"method":"GET","path":"/healthz"}' \
  --openapi-spec-path=/openapi.json

unkey environments settings update --project <project> --app web --environment preview \
  --dockerfile=Dockerfile \
  --root-directory=. \
  --port=8080 \
  --healthcheck='{"method":"GET","path":"/healthz"}' \
  --openapi-spec-path=/openapi.json

unkey deployments create --project <project> --app web --environment production
```

`deployments create` returns a deployment ID straight away. Poll it until `status` is `ready` (or `failed`, `cancelled`, `stopped`, `superseded`, `skipped`):

```bash
unkey deployments get --deployment-id=<deployment-id> --json
```

**Verify.** Success means these exit 0. The deployment page and `deployments get` list the domains.

```bash
unkey healthcheck https://<your-domain>.unkey.app/
unkey healthcheck https://<your-domain>.unkey.app/healthz
unkey healthcheck https://<your-domain>.unkey.app/openapi.json
unkey healthcheck https://<your-domain>.unkey.app/docs
```

**Rules for changes.** Keep `go 1.27.0` in `go.mod` and the `golang:1.27.5-alpine` build stage together, and keep them on a supported Go major. `golang.org/x/image` v0.49.0 needs Go 1.26 or newer, so keep it within what the build image supports. Keep `CGO_ENABLED=0` and install `libwebp-tools` in the runtime stage. Keep the process on `0.0.0.0` and `PORT`, the non-root user, and `pixelbox -healthcheck`. Keep `GET /healthz` returning 200 only when both tools are on `PATH`. Keep error bodies as `application/problem+json`. Keep `/openapi.json` in sync with the routes. Do not add an API key table. Run the check commands above before you open a pull request.

## Learn more

- [Unkey compute docs](https://www.unkey.com/docs/compute)
- [Dockerfile builds](https://www.unkey.com/docs/compute/build/dockerfile)
- [Build settings](https://www.unkey.com/docs/compute/configure/build-settings)
- [Health checks](https://www.unkey.com/docs/compute/configure/health-checks)
- [Runtime settings](https://www.unkey.com/docs/compute/configure/runtime-settings)
- [API key authentication](https://www.unkey.com/docs/compute/gateway/api-key-auth)
- [Rate limiting](https://www.unkey.com/docs/compute/gateway/rate-limiting)
- [Unkey for agents](https://unkey.com/agents)

## License

MIT
