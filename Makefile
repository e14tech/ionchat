VERSION ?= 0.1.0
GO ?= go
DIST ?= dist
LDFLAGS := -s -w -X github.com/e14tech/ionchat/internal/version.buildVersion=$(VERSION)

ifeq ($(OS),Windows_NT)
BIN := ionchat.exe
EXE_LDFLAGS := -H windowsgui
else
BIN := ionchat
EXE_LDFLAGS :=
endif

.PHONY: all build test fmt vet clean

all: build

build:
	mkdir -p $(DIST)
	$(GO) build -ldflags "$(LDFLAGS) $(EXE_LDFLAGS)" -o $(DIST)/$(BIN) ./cmd/ionchat

test:
	$(GO) test -race ./...

fmt:
	gofmt -w .

vet:
	$(GO) vet ./...

clean:
	rm -rf $(DIST) ionchat ionchat.exe
