HOST_PKGS := ./internal/domain/... ./internal/app/... ./internal/adapter/jsonl/... ./cmd/summary/... ./cmd/resolve/...

.PHONY: check fmt vet test lint image test-kt2 lint-all

check: fmt vet test lint image

test-kt2:
	python3 -m unittest scripts/test_kt2_analyze.py

fmt:
	@out=$$(gofmt -l cmd internal); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet $(HOST_PKGS)

test:
	go test -race -count=1 $(HOST_PKGS)

lint:
	golangci-lint run $(HOST_PKGS)

image:
	docker build -q -t p09-loadgen .

lint-all:
	docker build -q --target build -t p09-build .
	docker run --rm -v "$(CURDIR)":/src -w /src p09-build sh -c 'curl -fsSL https://raw.githubusercontent.com/golangci/golangci-lint/HEAD/install.sh | sh -s -- -b /tmp v2.11.4 >/dev/null && /tmp/golangci-lint run ./...'
