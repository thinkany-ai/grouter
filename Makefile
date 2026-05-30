.PHONY: build web clean dev dev-fe dev-be

build: web
	go build -o grouter .

web:
	cd web && npm install && npm run build
	rm -rf dist
	cp -r web/dist dist

clean:
	rm -f grouter
	rm -rf dist tmp

# Start both frontend (Vite HMR) and backend (air hot reload)
dev:
	@trap 'kill 0' EXIT; \
	$(MAKE) dev-be & \
	$(MAKE) dev-fe & \
	wait

dev-fe:
	cd web && npm run dev

dev-be:
	air
