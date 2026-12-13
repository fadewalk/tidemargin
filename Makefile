.PHONY: all web build run dev test fmt vet clean docker

BINARY := bin/tidemargin

all: build

web:
	cd web && npm install --registry=https://registry.npmmirror.com && npm run build

build: web
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o $(BINARY) ./cmd/tidemargin

run: build
	./$(BINARY)

# 前后端分离开发：先跑这个，再另开终端 cd web && npm run dev
dev:
	go run ./cmd/tidemargin -addr :8787 -web ./web/dist

test:
	go test ./...

fmt:
	gofmt -w cmd internal web/embed.go

vet:
	go vet ./...

docker:
	docker build -t tidemargin:dev .

clean:
	rm -rf bin
	rm -rf web/dist/assets
