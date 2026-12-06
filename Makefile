.PHONY: build test lint
build:
	go build -o updater .

test:
	go test ./...

lint:
	@files=$$(gofmt -l .) || exit 1; \
	if [ -n "$$files" ]; then \
		printf 'Run gofmt -w on these files:\n%s\n' "$$files"; exit 1; \
	fi
	go vet ./...
	@for script in docker.sh pipx.sh remote.sh; do sh -n "$$script" || exit 1; done
