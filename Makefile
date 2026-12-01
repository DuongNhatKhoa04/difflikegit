BIN := bin
LDFLAGS := -s -w

.PHONY: build windows test vet

build:
	go build -ldflags "$(LDFLAGS)" -o $(BIN)/dbgit ./cmd/dbgit

windows:
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o $(BIN)/dbgit.exe ./cmd/dbgit

test:
	go test ./...

vet:
	go vet ./...
