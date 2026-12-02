.PHONY: all web daemon desktop test clean

all: web daemon desktop

web:
	cd web && npm run build

daemon:
	mkdir -p build
	cd daemon && go build -trimpath -ldflags="-s -w" -o ../build/cecad ./cmd/cecad

desktop:
	mkdir -p build
	gcc -O2 -Wall -Wextra -o build/ceca desktop/src/main.c $$(pkg-config --cflags --libs gtk4 webkitgtk-6.0)

test:
	cd daemon && go test -v ./...
	cd web && npm run typecheck

clean:
	rm -rf build web/dist daemon/internal/server/webdist/*
	touch daemon/internal/server/webdist/.gitkeep
