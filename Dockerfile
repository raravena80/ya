FROM golang:1.24-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w -X github.com/raravena80/ya/cmd.Version=0.3.0" -o /out/ya .

FROM alpine:3.20

RUN apk add --no-cache ca-certificates openssh-client

COPY --from=builder /out/ya /usr/local/bin/ya

ENTRYPOINT ["/usr/local/bin/ya"]
CMD ["--help"]
