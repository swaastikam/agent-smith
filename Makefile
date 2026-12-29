CONFIG_PATH ?= configs/dev.yaml
export CONFIG_PATH

BINARY ?= bin/gateway

BASE_URL := $(shell go run ./tools/configvar base-url)

.PHONY: build run test fmt tidy curl-health curl-chat curl-tool curl-parallel-tool curl-responses curl-azure curl-stream curl-anthropic curl-gemini smoke

build:
	CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o $(BINARY) ./cmd/gateway

run:
	go run ./cmd/gateway

test:
	go test ./...

fmt:
	go fmt ./...

tidy:
	go mod tidy

curl-health:
	curl -s $(BASE_URL)/v1/check/health

curl-chat:
	curl -s $(BASE_URL)/v1/chat/completions \
		-H "Content-Type: application/json" \
		-H "X-Tenant-ID: acme" \
		-d @testdata/openai/basic_chat.json

curl-tool:
	curl -s $(BASE_URL)/v1/chat/completions \
		-H "Content-Type: application/json" \
		-H "X-Tenant-ID: acme" \
		-d @testdata/openai/tool_call_request.json

curl-parallel-tool:
	curl -s $(BASE_URL)/v1/chat/completions \
		-H "Content-Type: application/json" \
		-H "X-Tenant-ID: acme" \
		-d @testdata/openai/parallel_tool_call_request.json

curl-responses:
	curl -s $(BASE_URL)/v1/responses \
		-H "Content-Type: application/json" \
		-H "X-Tenant-ID: acme" \
		-d @testdata/openai/responses_basic.json

curl-azure:
	curl -s $(BASE_URL)/v1/chat/completions \
		-H "Content-Type: application/json" \
		-H "X-Tenant-ID: acme" \
		-H "X-Gateway-Route: azure" \
		-d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}'

curl-stream:
	curl -N $(BASE_URL)/v1/chat/completions \
		-H "Content-Type: application/json" \
		-H "X-Tenant-ID: acme" \
		-d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"stream":true}'

curl-anthropic:
	curl -s $(BASE_URL)/v1/chat/completions \
		-H "Content-Type: application/json" \
		-H "X-Tenant-ID: acme" \
		-H "X-Gateway-Route: haiku" \
		-d '{"model":"claude-3-haiku-20240307","messages":[{"role":"user","content":"hello"}]}'

curl-gemini:
	curl -s $(BASE_URL)/v1/chat/completions \
		-H "Content-Type: application/json" \
		-H "X-Tenant-ID: acme" \
		-H "X-Gateway-Route: flash" \
		-d '{"model":"gemini-2.0-flash","messages":[{"role":"user","content":"hello"}]}'

smoke: curl-health curl-chat curl-tool curl-responses
