# Build da Lambda Authorizer para Linux (LocalStack/Docker)
# Saída: dist/bootstrap + dist/function.zip

.PHONY: build clean zip

build:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bootstrap main.go
	mkdir -p dist
	mv bootstrap dist/

zip: build
	cd dist && zip -q function.zip bootstrap

clean:
	rm -rf dist bootstrap
