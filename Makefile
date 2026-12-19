HZ ?= hz
WIRE ?= wire
MODULE_NAME := github.com/everfid-ever/pnl-engine
IDL_DIR ?= $(CURDIR)/idl
MAIN_IDL := $(abspath $(IDL_DIR)/api.thrift)

IDL_OPTIONS := --idl "$(MAIN_IDL)" -I "$(abspath $(IDL_DIR))"
EXTRA_OPTIONS := --unset_omitempty=true --enable_extends=true

.PHONY: generate update update-macos check-generated check-wire check-errors check-layers wire check

update:
	$(HZ) update $(IDL_OPTIONS) --mod $(MODULE_NAME) $(EXTRA_OPTIONS)

generate update-macos: update

check-generated:
	HZ="$(HZ)" IDL_DIR="$(abspath $(IDL_DIR))" python3 script/check_generated.py

check-wire:
	WIRE="$(WIRE)" python3 script/check_wire.py

wire:
	$(WIRE) ./biz/application

check-errors:
	python3 script/check_errors.py

check-layers:
	python3 script/check_layers.py

check: check-errors check-layers
	go vet ./...
	go build ./...
