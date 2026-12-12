FROM golang:1.27.4 AS build
RUN apt-get update && apt-get install -y --no-install-recommends protobuf-compiler \
    && rm -rf /var/lib/apt/lists/*
RUN go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.35.1 \
    && go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1
WORKDIR /src
COPY go.mod go.sum ./
COPY proto ./proto
RUN mkdir -p gen/chordpb \
    && protoc --go_out=. --go_opt=module=chord --go-grpc_out=. --go-grpc_opt=module=chord proto/chord.proto
COPY cmd ./cmd
COPY internal ./internal
RUN go mod tidy \
    && go test ./internal/... \
    && CGO_ENABLED=0 go build -o /out/chord-node ./cmd/chord-node \
    && CGO_ENABLED=0 go build -o /out/chord-cli ./cmd/chord-cli

FROM alpine:3.20 AS node
RUN apk add --no-cache iproute2-tc
COPY --from=build /out/chord-node /usr/local/bin/
COPY docker/netem.sh /usr/local/bin/
ENTRYPOINT ["netem.sh", "chord-node"]

FROM alpine:3.20 AS cli
RUN apk add --no-cache iproute2-tc su-exec
COPY --from=build /out/chord-cli /usr/local/bin/
COPY docker/netem.sh /usr/local/bin/
ENTRYPOINT ["netem.sh", "chord-cli"]
