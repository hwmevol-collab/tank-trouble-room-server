FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /directory .
FROM scratch
COPY --from=build /directory /directory
USER 65534:65534
ENTRYPOINT ["/directory"]

