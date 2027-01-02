# Build, test and package whitegopher. Release archives are static binaries
# (CGO_ENABLED=0) with the version stamped in.
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
PLATFORMS ?= linux/amd64 linux/arm64 linux/arm darwin/amd64 darwin/arm64 freebsd/amd64
LDFLAGS    = -s -w -X main.version=$(VERSION)
GENERATED_FILES := internal/icaltime/windows_zones_gen.go \
	internal/icaltime/testdata/zoneinfo.zip \
	internal/icaltime/testdata/zoneinfo.source.json

.PHONY: build test release clean generate check-generated update-tzdata

build:
	CGO_ENABLED=0 go build -ldflags '$(LDFLAGS)' -o whitegopher ./cmd/whitegopher

# Needs a MariaDB/MySQL server; see README.md.
test:
	go vet ./...
	go test -p 1 ./...

generate:
	go generate ./internal/icaltime

check-generated: generate
	go test ./internal/gen/windowszones ./internal/gen/tzdata ./internal/icaltime
	git diff --exit-code -- $(GENERATED_FILES)

update-tzdata:
	@test -n "$(GO_TZ_SOURCE_COMMIT)" || { echo "set GO_TZ_SOURCE_COMMIT to the full Go source commit"; exit 1; }
	cd internal/icaltime && go run ../gen/tzdata -update -commit "$(GO_TZ_SOURCE_COMMIT)"
	$(MAKE) generate

# dist/whitegopher_<version>_<os>_<arch>.tar.gz plus dist/SHA256SUMS
release:
	rm -rf dist && mkdir -p dist
	set -e; for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		name=whitegopher_$(VERSION)_$${os}_$${arch}; \
		mkdir -p dist/$$name; \
		GOOS=$$os GOARCH=$$arch GOARM=7 CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o dist/$$name/whitegopher ./cmd/whitegopher; \
		cp -r LICENSE README.md docs deploy dist/$$name/; \
		tar -C dist -czf dist/$$name.tar.gz $$name; \
		rm -rf dist/$$name; \
	done
	cd dist && sha256sum *.tar.gz > SHA256SUMS

clean:
	rm -rf dist whitegopher
