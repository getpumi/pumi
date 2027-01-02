# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: The Form 31 Authors

# The commands that developers, agents and CI run (decision 0088).

.DEFAULT_GOAL := build

# go test picks a new random seed when SHUFFLE is "on" and prints it as
# "-test.shuffle <seed>" when a test fails. Run "make test SHUFFLE=<seed>" to
# repeat that order.
SHUFFLE ?= on
# The golden cases of cmd/f31 replay each run from every write position, so
# that package takes more than go test's default 10 minutes on CI's runners.
TEST_FLAGS := -race -shuffle=$(SHUFFLE) -count=1 -timeout=30m
# A program built with -race sleeps one second when it exits while it has more
# than one thread, so that the race detector can report what those threads do
# last (GORACE's atexit_sleep_ms, 1000 by default). Many tests start the test
# binary again as a fake adapter, and each such run would last a second longer;
# Go's own runtime tests turn the sleep off for their child processes the same
# way. The race detector still checks every access while the program runs.
TEST_ENV := GORACE=atexit_sleep_ms=0
# TEST_RUNS are the five runs of make test.
TEST_RUNS := test-core test-api test-api-older test-conformance test-conformance-older

# GO_OLDER is the older supported Go release, on which the api and
# conformance modules are also tested (decisions 0085, 0117 and 0244). The
# devcontainer image sets FORM31_GO_OLDER and has that toolchain in its module
# cache.
GO_OLDER ?= $(FORM31_GO_OLDER)

# IMAGE is the repository in the GitHub container registry that holds the
# devcontainer images (decision 0113).
IMAGE ?= ghcr.io/getpumi/pumi-devcontainer

# RANGE is the range of commits that make dco checks. CI sets it to the base
# and head commits of the pull request.
RANGE ?= origin/main..HEAD

# BASE is the commit against which make spdx checks only the files added or
# changed up to HEAD. When it is empty, make spdx checks every file of the
# tree. CI sets it to the base commit of the pull request.
BASE ?=

# AGAINST is the commit or tree whose protobuf schema make buf compares with
# the working tree's in buf breaking (decision 0090). CI sets it to the first
# parent of the commit it checks. Not given, it is origin/main, or, where
# origin/main does not resolve, as in the workspace of an agent run, the
# plan's base tree at refs/form31/base (decision 0483).
AGAINST ?= $(if $(shell git rev-parse --quiet --verify 'origin/main^{commit}' 2>/dev/null),origin/main,refs/form31/base)

# BUF runs the pinned buf (decision 0086).
BUF := go tool -modfile=tools/buf.mod buf

.PHONY: build test $(TEST_RUNS) lint dco spdx imports license notices pins image generate parsers buf cedar

# build compiles every package in the three modules and writes the six
# binaries to bin/.
build:
	go build ./...
	go build -o bin/ ./cmd/...
	cd api && go build ./...
	cd conformance && go build ./...

# test runs the tests of the three modules (decisions 0117 and 0244), runs
# those of the api and conformance modules again on the older Go release, which
# adapters may build with, and writes a coverage profile for each run to
# coverage/. The five runs, TEST_RUNS, run at the same time, and make prints
# the output of each when it ends, so that the output of one run stays together.
test:
	@test -n "$(GO_OLDER)" || { echo "make test: GO_OLDER is not set; run make test in the devcontainer" >&2; exit 1; }
	mkdir -p coverage
	$(MAKE) --no-print-directory -j$(words $(TEST_RUNS)) --output-sync=target $(TEST_RUNS)

test-core:
	$(TEST_ENV) go test $(TEST_FLAGS) -coverprofile=coverage/core.out ./...

test-api:
	cd api && $(TEST_ENV) go test $(TEST_FLAGS) -coverprofile=../coverage/api.out ./...

test-api-older:
	cd api && $(TEST_ENV) GOTOOLCHAIN=$(GO_OLDER) go test $(TEST_FLAGS) -coverprofile=../coverage/api-$(GO_OLDER).out ./...

test-conformance:
	cd conformance && $(TEST_ENV) go test $(TEST_FLAGS) -coverprofile=../coverage/conformance.out ./...

test-conformance-older:
	cd conformance && $(TEST_ENV) GOTOOLCHAIN=$(GO_OLDER) go test $(TEST_FLAGS) -coverprofile=../coverage/conformance-$(GO_OLDER).out ./...

# lint runs the nolint check on the whole repository (decision 0110), first
# because it is fast, and then golangci-lint with .golangci.yml on the three
# modules (decision 0109).
lint:
	go run ./internal/checks/cmd/nolint
	golangci-lint run ./...
	cd api && golangci-lint run --config ../.golangci.yml ./...
	cd conformance && golangci-lint run --config ../.golangci.yml ./...

# dco runs the DCO check (decisions 0070 and 0081) on the commits in RANGE,
# merge commits included.
dco:
	go run ./internal/checks/cmd/dco "$(RANGE)"

# spdx runs the SPDX header check (decision 0068) on every file of the tree,
# or, when BASE is set, on the files added or changed between BASE and HEAD.
spdx:
	go run ./internal/checks/cmd/spdx $(if $(BASE),"$(BASE)")

# imports runs the import graph check (decision 0108) with the rules and the
# third-party allowlists in .form31/imports.json, and reports the third-party
# modules that each binary links.
imports:
	go run ./internal/checks/cmd/imports

# license runs the dependency license check (decisions 0075 to 0078) on the
# modules that the six binaries include and on the Go standard library, with
# the pinned Trivy and the policy and exceptions in .form31/.
license:
	go run ./internal/checks/cmd/license

# notices runs the license check and, when it passes, writes
# bin/THIRD_PARTY_NOTICES for the release archives and images (decisions 0079
# and 0130).
notices:
	go run ./internal/checks/cmd/license -notices bin/THIRD_PARTY_NOTICES

# pins runs the pin report (decision 0115): it asks the Go module proxy for
# newer releases of golangci-lint, Trivy, Go and each tool module in tools/,
# and fails when a pin is out of date. A newer Go minor release is due one
# month after its x.y.1 (decision 0085). It needs network access, so CI runs it
# only in the weekly pins workflow.
pins:
	go run ./internal/checks/cmd/pins

# generate writes the Go code of the protobuf schema in api/proto to api/gen,
# and a JSON Schema of each top-level message to api/gen/jsonschema (decision
# 0160), with the pinned buf and plugins, without the Buf Schema Registry
# (decision 0090). The generated files are committed, and a test in
# internal/checks/bufconfig fails when they are not what generate writes.
generate:
	$(BUF) generate

# parsers writes the built-in quote parsers, WebAssembly modules, to
# internal/runner/quote/wasm from the Go source there (decision 0602). The
# modules are committed, and TestTheCommittedParsersAreCurrent, which make test
# runs, fails when they are not what parsers writes.
parsers:
	go test ./internal/runner/quote -run '^TestTheCommittedParsersAreCurrent$$' -count=1 -update

# buf runs buf lint on the protobuf schema and buf breaking against the schema
# at AGAINST (decisions 0041 and 0090). buf fails on a side with no .proto
# files, so when AGAINST has none in api/proto, buf breaking has nothing to
# compare and is skipped; a name that is neither a commit nor a tree fails.
# buf's git input checks out only commits, so buf reads a tree from a tar
# archive of its buf.yaml and api/proto on standard input (decision 0483).
buf:
	$(BUF) lint
	@git rev-parse --quiet --verify "$(AGAINST)^{tree}" >/dev/null 2>&1 || { echo "make buf: AGAINST=$(AGAINST) is not a commit or a tree$(if $(filter file,$(origin AGAINST)),; AGAINST was not given and origin/main does not resolve)" >&2; exit 1; }
	@if ! git ls-tree -r --name-only "$(AGAINST)" -- api/proto | grep -q '\.proto$$'; then \
		echo "make buf: $(AGAINST) has no .proto files in api/proto, so buf breaking has nothing to compare" >&2; \
	elif git rev-parse --quiet --verify "$(AGAINST)^{commit}" >/dev/null 2>&1; then \
		echo "$(BUF) breaking --against .git#ref=$(AGAINST)"; \
		$(BUF) breaking --against ".git#ref=$(AGAINST)"; \
	else \
		echo "git archive --format=tar $(AGAINST) -- buf.yaml api/proto | $(BUF) breaking --against -#format=tar"; \
		git archive --format=tar "$(AGAINST)" -- buf.yaml api/proto | $(BUF) breaking --against "-#format=tar"; \
	fi

# cedar runs the pinned Rust Cedar CLI on the Cedar policies that git tracks
# (decision 0146): cedar format --check on every policy file, cedar validate
# in strict mode, with warnings as failures, on the core invariants and on
# every other policy set together with them, and cedar run-tests on every
# x.tests.json file, with the policies of x.cedar beside it. It fails when
# the cedar on the PATH is not the version pinned in .devcontainer/Dockerfile.
cedar:
	go run ./internal/checks/cmd/cedar

# image prints the reference by digest of the devcontainer image for the
# committed content of .devcontainer/, which it tags with the git tree hash of
# that directory (decision 0113). It builds and pushes the image first when the
# registry reports that the tag is not found; any other registry error stops
# it, so an existing tag is never rebuilt. Everything except the reference goes
# to stderr. It needs a docker login to ghcr.io.
image:
	@test -z "$$(git status --porcelain -- .devcontainer)" || { echo "make image: .devcontainer/ has uncommitted changes" >&2; exit 1; }
	@ref=$(IMAGE):$$(git rev-parse HEAD:.devcontainer) && \
	if err=$$(docker buildx imagetools inspect "$$ref" 2>&1 >/dev/null); then \
		echo "make image: found $$ref" >&2; \
	elif echo "$$err" | grep -q ': not found$$'; then \
		echo "make image: building $$ref" >&2 && \
		docker build --tag "$$ref" .devcontainer >&2 && \
		docker push "$$ref" >&2; \
	else \
		echo "$$err" >&2; exit 1; \
	fi && \
	digest=$$(docker buildx imagetools inspect "$$ref" --format '{{.Manifest.Digest}}') && \
	echo "$$digest" | grep -Eqx 'sha256:[0-9a-f]{64}' && \
	echo "$(IMAGE)@$$digest"
