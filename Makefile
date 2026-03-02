.PHONY: all build clean install test lint

BINS := registry-mirror-scope registry-mirror-dig registry-mirror-publish
BINDIR := bin

all: build

build: $(addprefix $(BINDIR)/,$(BINS))

$(BINDIR)/%: cmd/%/main.go pkg/registrymirror/*.go
	@mkdir -p $(BINDIR)
	go build -o $@ ./cmd/$*

clean:
	rm -rf $(BINDIR)

install: build
	install -m 755 $(BINDIR)/* $(GOPATH)/bin/

test:
	go test -v ./...

lint:
	golangci-lint run ./...

.PHONY: ensure
ensure:
	go mod download
	go mod tidy
