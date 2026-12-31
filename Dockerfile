FROM golang:1.27.1-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api
RUN CGO_ENABLED=0 go build -o /out/seed ./cmd/seed

FROM alpine:3.23.2
RUN apk add --no-cache ca-certificates
WORKDIR /opt/app
COPY --from=build /out/api ./api
COPY --from=build /out/seed ./seed
EXPOSE 8081
CMD ["/opt/app/api"]
#
