.PHONY: test test-unit test-integration test-e2e-qemu test-e2e-lxc build coverage lint

test: test-unit

# sudo-rs ignores -E: forward the stemcell spec inputs explicitly, and make the
# stemcell specs fail instead of skip when STEMCELL_PATH is given.
STEMCELL_ENV = STEMCELL_PATH="$$STEMCELL_PATH" STEMCELL_ARCH="$$STEMCELL_ARCH" \
	EXPECT_AGENT_LOG="$$EXPECT_AGENT_LOG" $${STEMCELL_PATH:+REQUIRE_STEMCELL=1}

test-unit:
	go test ./... -coverprofile=coverage.out

test-integration-qemu:
	sudo env LIBVIRT_URI=qemu:///system REQUIRE_LIBVIRT=1 $(STEMCELL_ENV) $$(command -v go) test -tags integration -mod=vendor ./...

test-integration-lxc:
	sudo env LIBVIRT_URI=lxc:/// REQUIRE_LIBVIRT=1 $(STEMCELL_ENV) $$(command -v go) test -tags integration -mod=vendor ./...

build:
	mkdir -p bin
	go build -o bin/cpi ./main/

coverage:
	go tool cover -html=coverage.out

lint:
	golangci-lint run ./...
