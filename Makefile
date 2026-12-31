.PHONY: e2e e2e-changed e2e-deps test build docker-build docker-up docker-down dev-up dev-down dev-rebuild lint fmt fmt-check test-changed test-full cover

# The project's Go version, not this computer's: another one can behave otherwise, and GitHub and the image use this one.
export GOTOOLCHAIN := go$(shell sed -n 's/^go //p' go.mod)

test:
	go test ./... -race -count=1

build:
	CGO_ENABLED=0 go build -ldflags="-s -w" -o formward .

# Production
docker-build:
	docker compose build

docker-up:
	docker compose up -d

docker-down:
	docker compose down

# Development (with Mailpit for email testing)
dev-up:
	docker compose -f docker-compose.yml -f docker-compose.dev.yml up -d

dev-down:
	docker compose -f docker-compose.yml -f docker-compose.dev.yml down

dev-rebuild:
	docker compose -f docker-compose.yml -f docker-compose.dev.yml down
	docker compose -f docker-compose.yml -f docker-compose.dev.yml up -d --build

# CI runs this too. ./... leaves out testdata, so the script that makes the old data is named.
lint:
	go vet ./... ./testdata/upgrade/...
	go build -o /dev/null .

# The gofmt of that version too: another one sets some lines otherwise.
fmt:
	"$$(go env GOROOT)/bin/gofmt" -w $$(git ls-files '*.go')

fmt-check:
	@out=$$("$$(go env GOROOT)/bin/gofmt" -l $$(git ls-files --cached --others --exclude-standard '*.go')) && [ -z "$$out" ] || { echo "not gofmt-clean:"; echo "$$out"; exit 1; }

# The gates' tests; a task leaves out the ones marked slow. Results also go to work/test/ as JSON, which run-gates.sh reads to name a failed test.
test-changed:
	@if [ -z "$(PKGS)" ]; then echo "no Go package changed"; else scripts/go-test.sh -skip '^TestSlow_' $(PKGS); fi

test-full:
	scripts/go-test.sh ./...

# Before a release: fails a package under its coverage minimum, 90% for a sensitive one and 80% elsewhere.
cover:
	scripts/cover.sh

# Browser tests (e2e/): they build the program and start it on an empty folder of its own. E2E_ARGS goes to Playwright.
e2e-deps:
	cd e2e && { [ node_modules/.package-lock.json -nt package-lock.json ] || npm ci --no-audit --no-fund; }
	cd e2e && npx playwright install chromium

e2e: e2e-deps
	cd e2e && npx playwright test $(E2E_ARGS)

# The browser tests a branch needs since BASE: every one, only the changed specs, or none.
# The "/" before a spec has Playwright take that one, and none whose name only ends the same.
e2e-changed:
	@scope=$$(.claude/workflow/scripts/wf e2e-scope --base "$(BASE)") || exit 1; \
	case "$$scope" in \
	all) $(MAKE) e2e ;; \
	specs*) $(MAKE) e2e E2E_ARGS="$$(printf '%s\n' "$$scope" | sed -e 1d -e 's|^|/|' | tr '\n' ' ')$(E2E_ARGS)" ;; \
	none) echo "no page changed: no browser test" ;; \
	*) echo "e2e-changed: unknown scope: $$scope" >&2; exit 1 ;; \
	esac
