.PHONY: vet test run docker

vet:
	go vet ./...

test:
	go test -race ./...

run:
	go run ./cmd/pixelbox

docker:
	docker build -t pixelbox:dev .
	docker run --rm -p 8080:8080 pixelbox:dev
