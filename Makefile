.PHONY: build build-proxyonly test race check cross golden proxyonly-deps history secrets fmt

MODULE   := github.com/wir-drei-digital/m365-cli
VERSION  ?= dev
# The default client ID is empty in development builds; then sign-in needs
# M365_CLIENT_ID or account.<name>.client_id. Never commit a real one.
CLIENT_ID ?=
LDFLAGS  := -s -w -X $(MODULE)/internal/cli.Version=$(VERSION) -X $(MODULE)/internal/config.DefaultClientID=$(CLIENT_ID)

export CGO_ENABLED=0

build:
	go build -ldflags "$(LDFLAGS)" -o bin/m365 ./cmd/m365

build-proxyonly:
	go build -tags proxyonly -ldflags "-s -w -X $(MODULE)/internal/cli.Version=$(VERSION)" -o bin/m365-proxyonly ./cmd/m365

test:
	go test ./...

# The race detector needs cgo.
race:
	CGO_ENABLED=1 go test -race ./...

# Regenerate the catalog golden file after reviewing the change.
golden:
	UPDATE_GOLDEN=1 go test ./internal/cli -run TestCatalogGolden

cross:
	GOOS=linux   GOARCH=amd64 go build -o /dev/null ./cmd/m365
	GOOS=linux   GOARCH=arm64 go build -o /dev/null ./cmd/m365
	GOOS=darwin  GOARCH=amd64 go build -o /dev/null ./cmd/m365
	GOOS=darwin  GOARCH=arm64 go build -o /dev/null ./cmd/m365
	GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/m365
	GOOS=windows GOARCH=arm64 go build -o /dev/null ./cmd/m365
	GOOS=linux   GOARCH=amd64 go build -tags proxyonly -o /dev/null ./cmd/m365
	GOOS=linux   GOARCH=arm64 go build -tags proxyonly -o /dev/null ./cmd/m365

# The proxyonly build must not link MSAL, the keychain or the token store.
proxyonly-deps:
	@if go list -deps -tags proxyonly ./cmd/m365 | grep -E 'microsoft-authentication-library|go-keyring|internal/(auth|store)$$'; then \
		echo "proxyonly build links sign-in or token code"; exit 1; \
	else echo "proxyonly-deps: ok"; fi

# gofmt over the tracked Go files (untracked local experiments are skipped).
fmt:
	@out="$$(gofmt -l $$(git ls-files '*.go'))"; \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; else echo "fmt: ok"; fi

history:
	go run ./tools/scanhistory

secrets:
	@if command -v gitleaks >/dev/null 2>&1; then gitleaks detect --source . --no-banner --redact; \
	else echo "secrets: gitleaks not installed, skipped (CI runs it)"; fi

# What CI runs.
check:
	$(MAKE) fmt
	go vet ./...
	go vet -tags proxyonly ./...
	go run honnef.co/go/tools/cmd/staticcheck@latest ./...
	go run honnef.co/go/tools/cmd/staticcheck@latest -tags proxyonly ./...
	go test ./...
	go test -tags proxyonly ./...
	$(MAKE) race
	$(MAKE) proxyonly-deps
	$(MAKE) history
	$(MAKE) secrets
	$(MAKE) cross
