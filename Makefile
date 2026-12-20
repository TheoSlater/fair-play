.PHONY: setup dev-server dev-web test check build

setup:
	npm --prefix apps/web ci

dev-server:
	JUKEBOX_MOCK=1 go run ./apps/server/cmd/fairplay

dev-web:
	npm --prefix apps/web run dev

test:
	go test ./apps/server/...
	npm --prefix apps/web test

check:
	go test -race ./apps/server/...
	npm --prefix apps/web run check

build:
	npm --prefix apps/web run build
	mkdir -p bin
	go build -o bin/fairplay ./apps/server/cmd/fairplay
