.PHONY: build test install clean help fmt \
	build-linux build-darwin build-darwin-amd64 build-darwin-arm64 build-windows build-all \
	managed-plist package sign signed-package notarize staple \
	require-clean

BINARY_NAME=punnet
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null)
LDFLAGS := $(if $(VERSION),-X main.version=$(VERSION),)
PKG_NAME := virtualpete.punnet.cli-$(VERSION).pkg
DIST ?= dist
MANAGED_PLIST := $(DIST)/virtualpete.punnet.cli.plist

ifeq ($(PUNNET_CODESIGN_IDENTITY),)
PUNNET_CODESIGN_IDENTITY := $(shell security find-identity -v -p codesigning 2>/dev/null | awk -F '"' '/Developer ID Application/ { print $$2; exit }')
endif
ifeq ($(PUNNET_PKG_SIGN_IDENTITY),)
PUNNET_PKG_SIGN_IDENTITY := $(shell security find-identity -v 2>/dev/null | awk -F '"' '/Developer ID Installer/ { print $$2; exit }')
endif
PUNNET_CODESIGN_IDENTIFIER ?= virtualpete.punnet.cli
ifeq ($(PUNNET_NOTARY_PROFILE),)
PUNNET_NOTARY_PROFILE := $(BUDDY_NOTARY_PROFILE)
endif
PUNNET_NOTARY_WAIT ?= 30m

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY_NAME) .

test:
	go test ./...

install: build
	go install -ldflags "$(LDFLAGS)" .

fmt:
	go fmt ./...

$(DIST):
	mkdir -p $(DIST)

build-linux: | $(DIST)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/punnet-linux-amd64 .
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/punnet-linux-arm64 .

build-darwin-amd64: | $(DIST)
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/punnet-darwin-amd64 .

build-darwin-arm64: | $(DIST)
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/punnet-darwin-arm64 .

build-darwin: build-darwin-amd64 build-darwin-arm64

build-windows: | $(DIST)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(DIST)/punnet-windows-amd64.exe .

build-all: build-linux build-darwin build-windows

managed-plist: build | $(DIST)
	./$(BINARY_NAME) --config packaging/config.yaml managed-plist $(MANAGED_PLIST)
	@echo "Managed preferences plist: $(MANAGED_PLIST)"
	@echo "Install with MDM as preference domain $(PUNNET_CODESIGN_IDENTIFIER)"

package: build
	@test "$$(uname -s)" = Darwin || { echo "make package is macOS-only"; exit 1; }
	@command -v crate >/dev/null || { echo "make package needs crate on PATH"; exit 1; }
	crate build --config crate.json $(if $(VERSION),--version "$(VERSION)",)

sign: build
	@test "$$(uname -s)" = Darwin || { echo "make sign is macOS-only"; exit 1; }
	@test -n "$(PUNNET_CODESIGN_IDENTITY)" || { echo "no Developer ID Application identity found; set PUNNET_CODESIGN_IDENTITY or install a Developer ID"; exit 1; }
	codesign --force --sign "$(PUNNET_CODESIGN_IDENTITY)" --options runtime --timestamp --identifier "$(PUNNET_CODESIGN_IDENTIFIER)" $(BINARY_NAME)
	@info=$$(codesign -dv --verbose=2 $(BINARY_NAME) 2>&1); \
	printf '%s\n' "$$info"; \
	case "$$info" in *Signature=adhoc*) echo "$(BINARY_NAME): ad-hoc signature rejected; use a Developer ID"; exit 1;; esac; \
	case "$$info" in *TeamIdentifier=not\ set*) echo "$(BINARY_NAME): TeamIdentifier not set"; exit 1;; esac; \
	echo "$$info" | grep -E 'TeamIdentifier=[A-Z0-9]+' >/dev/null || { echo "$(BINARY_NAME): missing TeamIdentifier"; exit 1; }

signed-package: sign
	@test "$$(uname -s)" = Darwin || { echo "make signed-package is macOS-only"; exit 1; }
	@test -n "$(PUNNET_PKG_SIGN_IDENTITY)" || { echo "no Developer ID Installer identity found; set PUNNET_PKG_SIGN_IDENTITY or install a Developer ID Installer certificate"; exit 1; }
	@command -v crate >/dev/null || { echo "make signed-package needs crate on PATH"; exit 1; }
	crate build --config crate.json $(if $(VERSION),--version "$(VERSION)",) --output $(PKG_NAME:.pkg=-unsigned.pkg)
	productsign --sign "$(PUNNET_PKG_SIGN_IDENTITY)" $(PKG_NAME:.pkg=-unsigned.pkg) $(PKG_NAME)
	@rm -f $(PKG_NAME:.pkg=-unsigned.pkg)
	@pkgutil --check-signature $(PKG_NAME)

require-clean:
	@if [ -n "$$(git status --porcelain)" ]; then \
		echo "make: working tree is dirty; commit or stash first"; \
		git status --porcelain >&2; \
		exit 1; \
	fi

export PUNNET_NOTARY_PROFILE
notarize: require-clean
	@test "$$(uname -s)" = Darwin || { echo "make notarize is macOS-only"; exit 1; }
	@test -n "$(PUNNET_NOTARY_PROFILE)" || { echo "set PUNNET_NOTARY_PROFILE=<notarytool keychain profile>"; exit 1; }
	$(MAKE) signed-package
	PUNNET_NOTARY_WAIT="$(PUNNET_NOTARY_WAIT)" ./scripts/notarize.sh "$(PKG_NAME)" "$(PUNNET_NOTARY_PROFILE)"

staple:
	@test "$$(uname -s)" = Darwin || { echo "make staple is macOS-only"; exit 1; }
	@test -e "$(PKG_NAME)" || { echo "make staple: missing $(PKG_NAME); build and notarize first"; exit 1; }
	@if xcrun stapler staple "$(PKG_NAME)"; then \
		xcrun stapler validate "$(PKG_NAME)"; \
	else \
		echo "make staple: no ticket for $(PKG_NAME) yet"; \
		exit 1; \
	fi

clean:
	rm -f $(BINARY_NAME) punnet-linux-amd64 punnet-darwin-amd64 punnet-darwin-arm64
	rm -rf $(DIST)
	rm -f virtualpete.punnet.cli-*.pkg *-unsigned.pkg

help:
	@echo "build            Build ./punnet"
	@echo "test             Run go test ./..."
	@echo "install          Install punnet with go install"
	@echo "fmt              Format Go sources"
	@echo "build-linux      Cross-compile Linux amd64 and arm64 into $(DIST)/"
	@echo "build-darwin     Cross-compile macOS amd64 and arm64 into $(DIST)/"
	@echo "build-windows    Cross-compile Windows amd64 into $(DIST)/"
	@echo "build-all        Cross-compile Linux, macOS, and Windows"
	@echo "managed-plist    Write the MDM preference-domain plist to $(MANAGED_PLIST)"
	@echo "package          Build and package punnet for macOS with crate"
	@echo "sign             Build and Developer ID sign the punnet binary"
	@echo "signed-package   Sign punnet, package it, and Developer ID sign the pkg"
	@echo "notarize         Require a clean git tree, then sign, package, notarize and staple"
	@echo "staple           Staple the pkg after an interrupted notarize wait"
	@echo "clean            Remove built binaries and $(DIST)/"
	@echo "sign: PUNNET_CODESIGN_IDENTITY defaults to the first Developer ID Application identity"
	@echo "signed-package: PUNNET_PKG_SIGN_IDENTITY defaults to the first Developer ID Installer identity"
	@echo "notarize: PUNNET_NOTARY_PROFILE=<notarytool keychain profile> (falls back to BUDDY_NOTARY_PROFILE)"
