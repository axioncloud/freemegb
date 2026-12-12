arch := $(shell go env GOARCH)
os := $(shell go env GOOS)
version ?= $(shell cat VERSION)
host_dir := bin/freemegb-$(version)_$(os)-$(arch)

.PHONY: all host test check linux_amd64 linux_i386 linux_arm windows_amd64 windows_i386 travisci host_deb clean

all: host

host:
	mkdir -p $(host_dir)
ifeq ($(os),windows)
	windres --input=freemegb_windows.rc --output=freemegb_windows.syso
	go build -ldflags "-H windowsgui" -o $(host_dir)/freemegb.exe .
else
	go build -o $(host_dir)/freemegb .
endif
	cp LICENSE README.md $(host_dir)/

test:
	go test ./core

check:
	go test -race ./...
	go vet ./...
	go build ./...

# Target GTK development libraries and a C cross-compiler must already be installed.
linux_amd64 linux_i386 linux_arm:
	mkdir -p bin/$@
	GOOS=linux GOARCH=$(if $(filter linux_i386,$@),386,$(if $(filter linux_arm,$@),arm,amd64)) CGO_ENABLED=1 go build -o bin/$@/freemegb .

windows_amd64 windows_i386:
	windres --input=freemegb_windows.rc --output=freemegb_windows.syso
	mkdir -p bin/$@
	GOOS=windows GOARCH=$(if $(filter windows_i386,$@),386,amd64) CGO_ENABLED=1 go build -ldflags "-H windowsgui" -o bin/$@/freemegb.exe .

travisci: host

host_deb: host
ifeq ($(os),linux)
	mkdir -p build/freemegb-$(version)_$(arch)
	cp -r installer_files/linux_$(arch)/. build/freemegb-$(version)_$(arch)/
	sed -i 's/^Version: .*/Version: $(version)/' build/freemegb-$(version)_$(arch)/DEBIAN/control
	mkdir -p build/freemegb-$(version)_$(arch)/usr/bin
	cp $(host_dir)/freemegb build/freemegb-$(version)_$(arch)/usr/bin/
	install -Dm644 LICENSE build/freemegb-$(version)_$(arch)/usr/share/doc/freemegb/copyright
	install -Dm644 README.md build/freemegb-$(version)_$(arch)/usr/share/doc/freemegb/README.md
	for size in 16 24 32 48 64 128 256; do \
		install -Dm644 ui/freemegb$$size.png build/freemegb-$(version)_$(arch)/usr/share/icons/hicolor/$${size}x$${size}/apps/ioncloud64-freemegb.png; \
	done
	mkdir -p dist
	dpkg-deb --root-owner-group --build build/freemegb-$(version)_$(arch) dist/
else
	$(error Debian packaging requires Linux)
endif

clean:
	rm -rf bin build dist
	rm -f freemegb_windows.syso
