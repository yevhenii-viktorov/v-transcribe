SERVER := media-server
DIR := /opt/v-transcribe

.PHONY: help test deploy logs

help: ## Show this help message
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-8s %s\n", $$1, $$2}'

test: ## Vet and run the unit tests
	cd api && test -z "$$(gofmt -l .)" && go vet ./... && go test -race ./...

deploy: test ## Copy to the media server, rebuild and restart there
	rsync -a --delete --exclude .git --exclude .claude --exclude data --exclude transcripts \
		--exclude whisper-models --exclude models --exclude config ./ $(SERVER):$(DIR)/
	ssh $(SERVER) 'cd $(DIR) && mkdir -p data && docker compose up -d --build'

logs: ## Follow the service's log on the server
	ssh $(SERVER) docker logs --tail 100 -f v-transcribe
