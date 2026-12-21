.PHONY: test build docker-build docker-up docker-down dev-up dev-down dev-rebuild lint fmt fmt-check test-changed test-full cover

test:
	go test ./... -race -count=1

build:
	CGO_ENABLED=0 go build -ldflags="-s -w" -o dsforms .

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

lint:
	go vet ./...
	go build -o /dev/null .

fmt:
	gofmt -w $$(git ls-files '*.go')

fmt-check:
	@out=$$(gofmt -l $$(git ls-files --cached --others --exclude-standard '*.go')); [ -z "$$out" ] || { echo "not gofmt-clean:"; echo "$$out"; exit 1; }

# The gates' tests; a task leaves out the ones marked slow. Results also go to work/test/ as JSON, which run-gates.sh reads to name a failed test.
test-changed:
	@if [ -z "$(PKGS)" ]; then echo "no Go package changed"; else scripts/go-test.sh -skip '^TestSlow_' $(PKGS); fi

test-full:
	scripts/go-test.sh ./...

# Before a release: fails a package under its coverage minimum, 90% for a sensitive one and 80% elsewhere.
cover:
	scripts/cover.sh
