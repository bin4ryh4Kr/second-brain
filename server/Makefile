VERSION := 0.2.0
LDFLAGS := -s -w

.PHONY: build test linux package run clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o brain ./cmd/brain

test:
	go vet ./...
	go test ./...

linux:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/brain-linux-amd64 ./cmd/brain
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/brain-linux-arm64 ./cmd/brain

# dist/brain-ubuntu-$(VERSION).tar.gz: copy to the server, untar, sudo ./install.sh
package: linux
	rm -rf dist/brain-ubuntu && mkdir -p dist/brain-ubuntu
	cp dist/brain-linux-* deploy/install.sh deploy/brain.service dist/brain-ubuntu/
	COPYFILE_DISABLE=1 tar --no-xattrs -C dist -czf dist/brain-ubuntu-$(VERSION).tar.gz brain-ubuntu
	@echo "✓ dist/brain-ubuntu-$(VERSION).tar.gz"

run: build
	./brain serve --vault ~/Brain

clean:
	rm -rf brain dist
