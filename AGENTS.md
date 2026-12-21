# Agent instructions

This repository is the Unkey Dockerfile template: Pixelbox, an image and QR API. The full guide for agents is the "For coding agents" section of [README.md](./README.md). The short version:

Start with [unkey.com/agents](https://unkey.com/agents) for how to connect to Unkey over MCP or the CLI. Everything below runs without an Unkey credential unless it says otherwise.

**Set up and check the code.** Run from the repository root. Install `cwebp` and `dwebp` if you want the WebP tests to run instead of skip. Every command must exit 0.

```bash
go vet ./...
go test -race ./...
```

**Check the image the way Unkey builds it.**

```bash
docker build -t pixelbox:ci .
docker run -d --name pixelbox -p 8080:8080 pixelbox:ci
./scripts/docker-smoke.sh http://127.0.0.1:8080
docker rm -f pixelbox
```

**Do not add an API key table, a custom API key check, or a rate limiter.** Unkey Gateway verifies `Authorization: Bearer` on `/v1/` and can rate limit there with zero app code. Public routes stay `/`, `/healthz`, `/openapi.json`, `/docs`, `/sample.png`, and `/favicon.svg`.

**Keep Go 1.27.** `go.mod` says `go 1.27.0` and the Dockerfile builds with `golang:1.27.5-alpine`. Keep them on the same Go release, and keep that release on a supported Go major. `golang.org/x/image` v0.49.0 needs Go 1.26 or newer, so do not bump it past what the build image supports.

**Deploy.** Needs Unkey CLI 2.1.1 and a CLI session from `unkey login`. The login is OAuth in the browser, so a human has to approve it: run `unkey login --no-browser`, hand them the printed URL, and wait for `Signed in.`. Then confirm the workspace before you deploy:

```bash
unkey whoami
unkey workspace list    # if you have more than one, pick it with: unkey workspace switch <workspace-id>
```

Set the Dockerfile path. A Dockerfile in the tree is not used until the environment build setting points at it.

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

**Rules for changes.** Keep `GET /healthz` returning 200 only when `cwebp` and `dwebp` are on `PATH`. Keep the binary static (`CGO_ENABLED=0`) and install `libwebp-tools` in the runtime stage. Keep the non-root user and `pixelbox -healthcheck`. Do not add an API key table. The gateway verifies Unkey API keys. Run the check commands above before you open a pull request.
