# Contributing to SEMAR

Bug reports and pull requests are welcome. For a large change, open an issue first so we can agree on the approach. Report security problems privately, as described in the [Security Policy](../SECURITY.md), not in an issue.

Contributions are accepted under the [Apache License, Version 2.0](../LICENSE).

Do not commit `.env` files, credentials, certificates, private keys, or database dumps. Use made-up names in issues, tests, diagrams, and screenshots, never real cloud names, addresses, or IDs.

## Set up

Fork the repository on GitHub, clone your fork, and branch from `main`:

```bash
git switch -c fix/short-description
```

You need Go 1.26 or newer, Node.js 24 or newer, `golangci-lint` v2, and Docker with Compose. Docker Buildx is needed only for multi-architecture images.

The [quick start](../README.md#quick-start) gives you a running stack to work against.

## Backend

```bash
make test           # go test -race
make lint           # golangci-lint
make build          # bin/semar-api, bin/semar-worker, bin/semar-labcheck
make generate       # regenerate internal/api/gen from api/openapi.yaml
make check-generate # fail if the generated code is out of date
make run-api        # listens on :8080 (needs SEMAR_DATABASE_URL)
make lab-verify     # read-only checks against a real cloud
make image          # image for linux/amd64 and linux/arm64
```

See the [lab verification runbook](runbooks/lab-verification.md) before running `make lab-verify`.

### Database tests

Each database test creates and drops its own database. Without the variable below they are skipped on your machine; in CI they fail. Point it at a PostgreSQL user that may create databases:

```bash
export SEMAR_TEST_DATABASE_URL='postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable'
```

### Change the API

Edit `api/openapi.yaml` first. Then run `make generate` and, in `web/`, `npm run gen:api`. A new operation also needs an access policy and a row in the authorization matrix test.

## Web UI

```bash
cd web
npm ci
npm run dev        # http://localhost:5173, forwards API calls to port 8080
npm run typecheck
npm run lint
npm test
npm run build
```

VNC consoles do not connect under `npm run dev`. Use `npm run build` and `npm run preview`, then open `http://localhost:4173`.

Read [DESIGN.md](../DESIGN.md) before changing a page, and [web/README.md](../web/README.md) for the folder layout.

## Add a provider driver

1. Implement `contract.CloudDriver` (plus optional interfaces such as `contract.IncrementalVMLister` where supported).
2. Wrap provider errors with the sentinels in `contract` (`ErrUnavailable`, `ErrUnauthorized`, and others).
3. Run the shared suite from the driver's tests:

```go
func TestReadOnlyContract(t *testing.T) {
	contracttest.RunReadOnly(t, func(t *testing.T) contract.CloudDriver {
		return mydriver.New(...)
	})
}
```

## Update a diagram

Diagrams live in `docs/diagrams/`. Each has an editable source, `NAME.excalidraw`, and one export, `NAME.svg`, used in both GitHub themes.

1. Open [excalidraw.com](https://excalidraw.com), choose **Open**, and pick the `.excalidraw` file.
2. Edit it. Keep the hand-drawn font (Excalifont) and the colors below.
3. Save it over the same `.excalidraw` file.
4. Choose **Export image** with **Background** on and **Dark mode** and **Embed scene** off. Export SVG as `NAME.svg`.
5. Update the `alt` text next to the image when the meaning changes. Check the page in both GitHub themes.

| Color | Meaning |
|---|---|
| Gray | A person or their browser |
| Blue | SEMAR |
| Purple | The database |
| Teal | Temporal |
| Orange | A cloud provider or identity provider |
| Red | Refused or failed |

A diagram shows what the code does today. Mark planned parts with a dashed outline.

## Update third-party notices

When you add, remove, or upgrade a Go module that ends up in a binary, update `THIRD_PARTY_NOTICES` and the license text in `third_party_licenses/`. List the modules in the binaries with:

```bash
go list -deps -f '{{with .Module}}{{.Path}} {{.Version}}{{end}}' ./cmd/... | sort -u
```

Ask before adding a dependency whose license is not MIT, BSD, ISC, or Apache-2.0.

## Open a pull request

Before you push, run the tests and lint for the parts you changed, and `git diff --check`.

Use [Conventional Commits](https://www.conventionalcommits.org/) for commit messages, such as `fix: keep the filter after sign-in`.

In the pull request, say what problem it solves, how you tested it, and what changes for people who already run SEMAR. Add screenshots for UI changes.
