# H2MP M0 portable targets. On Windows, run the PowerShell scripts directly.

.PHONY: fmt vet test race fuzz static build manifest-verify acceptance ci

fmt:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)

vet:
	go vet ./...

test:
	go test -count=1 ./...

race:
	CGO_ENABLED=1 go test -race ./...

fuzz:
	go test -run='^$$' -fuzz=FuzzDecodeManifest -fuzztime=2s ./internal/release

static:
	sh ./scripts/static-check.sh

build:
	sh ./scripts/build.sh

manifest-verify:
	sh ./scripts/manifest-verify.sh

acceptance:
	sh ./scripts/acceptance-m0.sh

ci:
	sh ./scripts/ci.sh
