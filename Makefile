PROTOC_VERSION := 36.2

GO_MOD := $(shell go list -m)

GENERATED := \
	logging/yarder/yarder.pb.go \
	logging/yarder/yarder_connect/yarder.connect.go

.PHONY: generated test lint fmt clean validate

default: validate

generated: $(GENERATED)

clean:
	rm -rf bin $(GENERATED)

test:
	go test -race ./...

lint:
	go tool golangci-lint run

fmt:
	find . -type f -name '*.go' $(foreach file,$(GENERATED),-not -path './$(file)') \
		-exec go tool goimports -local $(GO_MOD) -w {} +

validate: generated test lint fmt

logging/yarder/yarder.pb.go: logging/yarder/yarder.proto bin/protoc-gen-go bin/protoc
	bin/protoc --proto_path=. \
		--plugin=protoc-gen-go=bin/protoc-gen-go \
		--go_out=. \
		--go_opt=module=$(GO_MOD) \
		$<

logging/yarder/yarder_connect/yarder.connect.go: logging/yarder/yarder.proto bin/protoc-gen-connect-go bin/protoc
	bin/protoc --proto_path=. \
		--plugin=protoc-gen-connect-go=bin/protoc-gen-connect-go \
		--connect-go_out=. \
		--connect-go_opt=module=$(GO_MOD) \
		--connect-go_opt=package_suffix=_connect \
		$<

bin/protoc:
	go run ./tools/download-protoc -version $(PROTOC_VERSION) -dest $(@D)

bin/protoc-gen-go: go.mod go.sum Makefile
	mkdir -p $(@D)
	go build -o $@ google.golang.org/protobuf/cmd/protoc-gen-go

bin/protoc-gen-connect-go: go.mod go.sum Makefile
	mkdir -p $(@D)
	go build -o $@ connectrpc.com/connect/cmd/protoc-gen-connect-go
