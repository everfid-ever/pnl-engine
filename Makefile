HZ ?= hz
WIRE ?= wire
MODULE_NAME := github.com/everfid-ever/pnl-engine
IDL_DIR ?= $(CURDIR)/idl
MAIN_IDL := $(abspath $(IDL_DIR)/api.thrift)

IDL_OPTIONS := --idl "$(MAIN_IDL)" -I "$(abspath $(IDL_DIR))"
EXTRA_OPTIONS := --unset_omitempty=true --enable_extends=true

.PHONY: generate update update-macos check-generated wire check

update:
	$(HZ) update $(IDL_OPTIONS) --mod $(MODULE_NAME) $(EXTRA_OPTIONS)

generate update-macos: update

check-generated:
	HZ="$(HZ)" IDL_DIR="$(abspath $(IDL_DIR))" python3 scripts/check_generated.py

wire:
	$(WIRE) ./provider

check:
	go test ./...
	go vet ./...
	go build ./cmd/...
