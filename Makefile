.DEFAULT_GOAL := help

DICT := internal/morph/ipadic
DICT_URL := https://files.pythonhosted.org/packages/e7/4e/c459f94d62a0bef89f866857bc51b9105aff236b83928618315b41a26b7b/ipadic-1.0.0.tar.gz
DICT_SHA256 := f5923d31eca6131acaaf18ed28d8998665b1347b640d3a6476f64650e9a71c07
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: dict
dict: $(DICT)/sys.dic ## download the dictionary that go:embed needs

$(DICT)/sys.dic:
	@mkdir -p $(DICT) bin
	curl --proto '=https' -fsSL -o bin/ipadic.tar.gz $(DICT_URL)
	echo "$(DICT_SHA256)  bin/ipadic.tar.gz" | shasum -a 256 -c
	tar -xzf bin/ipadic.tar.gz -C $(DICT) --strip-components 3 ipadic-1.0.0/ipadic/dicdir
	touch $@

.PHONY: build
build: $(DICT)/sys.dic ## build the binary
	CGO_ENABLED=0 go build -ldflags "-s -w -X main.version=$(VERSION)" -o bin/katanuki ./cmd/katanuki

.PHONY: test
test: $(DICT)/sys.dic ## run all tests
	go vet ./...
	go test ./...

.PHONY: lint
lint: $(DICT)/sys.dic ## run linter
	golangci-lint run

.PHONY: licenses
licenses: $(DICT)/sys.dic ## collect the licenses to distribute with the binary
	mkdir -p bin/licenses
	module=$$(go list -m -f '{{.Dir}}' github.com/mattn/go-mecab-wasm2go) && \
		install -m 644 "$$module"/licenses/*.txt bin/licenses/ && \
		install -m 644 "$$module/LICENSE" bin/licenses/go-mecab-wasm2go.txt
	install -m 644 $(DICT)/COPYING bin/licenses/ipadic.txt

.PHONY: help
help: ## list commands
	@grep -E '^[a-z]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "%-10s %s\n", $$1, $$2}'
