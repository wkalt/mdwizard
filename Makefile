# The frontend bundle in web/dist is committed, so "go build" needs no node.
# Rebuild it with "make web" after changing anything under web/src.

.PHONY: build web test test-go test-web test-e2e check

# CGO_ENABLED=0 proves the binary needs no C toolchain and no shared libraries.
build: web
	CGO_ENABLED=0 go build -o mdwizard .

web: web/node_modules
	cd web && node build.mjs

web/node_modules: web/package.json
	cd web && PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm install --no-audit --no-fund
	touch web/node_modules

# Everything: static checks, unit tests in both languages, browser tests.
test: check test-web test-go test-e2e

check: web/node_modules
	go vet ./...
	gofmt -l . | (! grep .)
	cd web && npx tsc --noEmit

test-web: web/node_modules
	cd web && npm test

# The Go suite includes the cross-language CRDT test, which runs the
# TypeScript replica that test-web builds.
test-go: test-web
	go test ./...

test-e2e: build
	cd web && npx playwright test
