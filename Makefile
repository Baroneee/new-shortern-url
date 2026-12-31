.PHONY: run test generate-rsa-key seed docker-build swagger

run:
	go run ./cmd/api

test:
	go test ./...

generate-rsa-key:
	openssl genpkey -algorithm RSA -out private.pem -pkeyopt rsa_keygen_bits:2048
	openssl rsa -pubout -in private.pem -out public.pem

seed:
	go run ./cmd/seed

docker-build:
	docker compose build

swagger:
	go run github.com/swaggo/swag/cmd/swag@v1.16.6 init --parseInternal -g main.go -d ./cmd/api,./internal/app/handler,./internal/app/service,./internal/app/model --output docs
#
