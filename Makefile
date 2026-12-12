.PHONY: dev build test vet clean

dev:
	go tool mygo dev

build:
	go tool mygo build

test:
	go test ./...

vet:
	go vet ./...

clean:
	rm -rf build .mygo
