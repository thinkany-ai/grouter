.PHONY: build cli web clean dev dev-fe dev-be

build: web
	go build -o grouter .
	go build -o grouter-cli ./cmd/grouter-cli

cli:
	go build -o grouter-cli ./cmd/grouter-cli

web:
	cd web && npm ci && npm run build

clean:
	rm -f grouter
	rm -f grouter-cli
	rm -rf dist tmp web/dist

# Start both frontend (Vite HMR) and backend (air hot reload)
dev:
	@trap 'kill 0' EXIT; \
	$(MAKE) dev-be & \
	$(MAKE) dev-fe & \
	wait

dev-fe:
	cd web && npm run dev

dev-be:
	@mkdir -p dist && [ -f dist/index.html ] || echo '<html></html>' > dist/index.html
	air
