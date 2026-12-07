FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder

ARG TARGETOS=linux
ARG TARGETARCH=amd64

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/sentinel .

FROM alpine:3.21

RUN mkdir -p /data && chmod 700 /data
COPY --from=builder /out/sentinel /usr/local/bin/sentinel
RUN chmod +x /usr/local/bin/sentinel

EXPOSE 2222
VOLUME ["/data"]

ENTRYPOINT ["/usr/local/bin/sentinel"]
