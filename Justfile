default:
    just --list

fmt:
    gofmt -w .

test:
    go vet ./... && go test -race ./...

build:
    go build -o ./bin/interplan ./cmd/interplan

test-manual-complex-demo: build
    ./scripts/manual-complex-demo.sh

test-manual-complex-demo-no-open: build
    INTERPLAN_NO_OPEN=1 ./scripts/manual-complex-demo.sh

test-manual-poll-complex-demo html port: build
    INTERPLAN_PORT={{port}} ./bin/interplan poll {{html}} --timeout-ms 1000
