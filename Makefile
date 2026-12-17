BINARY := decodesrc
OUT    := bin/$(BINARY)

.PHONY: build test vet install clean

build:
	@mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(OUT) ./cmd/decodesrc

test:
	go test -race -v ./...

vet:
	go vet ./...

install:
	go install ./cmd/decodesrc

clean:
	rm -rf bin dist
