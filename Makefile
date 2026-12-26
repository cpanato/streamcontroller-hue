APP      := com.core447.StreamController
ID       := io_github_cpanato_Hue
PLUGINS  := $(HOME)/.var/app/$(APP)/data/plugins
PYTHON   := uv run --no-project --python 3.13 --with-requirements tests/requirements.txt

.PHONY: build test test-go test-python smoke lint lint-go lint-python icons install uninstall

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/hue-deckd ./cmd/hue-deckd

test: test-go test-python

test-go:
	go test -race ./...

test-python: build
	CGO_ENABLED=0 go build -o bin/fake-bridge ./internal/huetest/fake-bridge
	$(PYTHON) python -m pytest -q tests

smoke: test-python
	flatpak run --command=python3 $(APP) "$(CURDIR)/tests/smoke_app.py" "$(CURDIR)"

lint: lint-go lint-python

lint-go:
	golangci-lint run

lint-python:
	$(PYTHON) ruff check .

icons:
	for i in assets/*.svg; do rsvg-convert -w 288 $$i -o $${i%.svg}.png; done
	rsvg-convert -w 512 -b '#1f2430' assets/light-on.svg -o store/Thumbnail.png

install: build
	ln -sfnT "$(CURDIR)" "$(PLUGINS)/$(ID)"

uninstall:
	rm -f "$(PLUGINS)/$(ID)"
