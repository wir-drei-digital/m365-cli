.PHONY: build build-proxyonly test check cross golden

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

# Regenerate the catalog golden file after reviewing the change.
golden:
	UPDATE_GOLDEN=1 go test ./internal/cli -run TestCatalogGolden

cross:
	GOOS=linux   GOARCH=amd64 go build -o /dev/null ./cmd/m365
	GOOS=linux   GOARCH=arm64 go build -o /dev/null ./cmd/m365
	GOOS=darwin  GOARCH=amd64 go build -o /dev/null ./cmd/m365
	GOOS=darwin  GOARCH=arm64 go build -o /dev/null ./cmd/m365
	GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/m365
	GOOS=linux   GOARCH=amd64 go build -tags proxyonly -o /dev/null ./cmd/m365
	GOOS=linux   GOARCH=arm64 go build -tags proxyonly -o /dev/null ./cmd/m365

# What CI runs.
check:
	go vet ./...
	go vet -tags proxyonly ./...
	go run honnef.co/go/tools/cmd/staticcheck@latest ./...
	go run honnef.co/go/tools/cmd/staticcheck@latest -tags proxyonly ./...
	go test ./...
	go test -tags proxyonly ./internal/cli
	$(MAKE) cross
