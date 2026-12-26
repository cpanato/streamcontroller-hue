APP      := com.core447.StreamController
ID       := io_github_cpanato_Hue
PLUGINS  := $(HOME)/.var/app/$(APP)/data/plugins
PYTHON   := uv run --no-project --python 3.13 --with pytest --with loguru python

.PHONY: build test smoke lint icons install uninstall

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/hue-deckd ./cmd/hue-deckd

test: build
	go test -race ./...
	CGO_ENABLED=0 go build -o bin/fake-bridge ./internal/huetest/fake-bridge
	$(PYTHON) -m pytest -q tests

smoke: test
	flatpak run --command=python3 $(APP) "$(CURDIR)/tests/smoke_app.py" "$(CURDIR)"

lint:
	golangci-lint run
	uvx ruff check .

icons:
	for i in on off unavailable; do rsvg-convert -w 288 assets/light-$$i.svg -o assets/light-$$i.png; done
	rsvg-convert -w 512 -b '#1f2430' assets/light-on.svg -o store/Thumbnail.png

install: build
	ln -sfnT "$(CURDIR)" "$(PLUGINS)/$(ID)"

uninstall:
	rm -f "$(PLUGINS)/$(ID)"
