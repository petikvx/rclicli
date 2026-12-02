VERSION ?= 0.1.0
ARCH    := amd64
PKG     := rclicli
DIST    := dist
STAGE   := $(DIST)/$(PKG)_$(VERSION)_$(ARCH)
DEB     := $(DIST)/$(PKG)_$(VERSION)_$(ARCH).deb

.PHONY: build test deb clean

build:
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) go build -trimpath \
		-ldflags "-s -w -X main.version=$(VERSION)" -o $(DIST)/$(PKG) .

test:
	go test ./...

# make deb [VERSION=0.2.0] : paquet Debian amd64 dans dist/
deb: build
	rm -rf $(STAGE)
	install -d $(STAGE)/DEBIAN $(STAGE)/usr/bin $(STAGE)/usr/share/doc/$(PKG)
	install -m 0755 $(DIST)/$(PKG) $(STAGE)/usr/bin/$(PKG)
	install -m 0644 README.md $(STAGE)/usr/share/doc/$(PKG)/README.md
	install -m 0644 packaging/copyright $(STAGE)/usr/share/doc/$(PKG)/copyright
	sed -e 's/@VERSION@/$(VERSION)/' -e 's/@ARCH@/$(ARCH)/' \
		-e "s/@SIZE@/$$(du -sk $(STAGE)/usr | cut -f1)/" \
		packaging/control > $(STAGE)/DEBIAN/control
	find $(STAGE) -type d -exec chmod 0755 {} +
	fakeroot dpkg-deb --build --root-owner-group $(STAGE) $(DEB)
	@echo "→ $(DEB)"

clean:
	rm -rf $(DIST)
