# This checkout (/opt/v-transcribe on media-server) is the live folder. The server has no Go,
# so tests run in a Go container.
GO := docker run --rm -u 1000:1000 -e HOME=/tmp -e GOCACHE=/tmp/gocache -e GOFLAGS=-buildvcs=false \
	-v $(CURDIR):/src -w /src/api golang:1.24

.PHONY: help test deploy logs

help: ## Show this help message
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-8s %s\n", $$1, $$2}'

test: ## gofmt check, vet and the unit tests with -race
	$(GO) sh -c 'test -z "$$(gofmt -l .)" && go vet ./... && go test -race ./...'

deploy: test ## Rebuild the image from this checkout and restart the container
	mkdir -p data
	docker compose up -d --build

logs: ## Follow the service's log
	docker logs --tail 100 -f v-transcribe
