FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
ARG COMMIT=unknown
RUN CGO_ENABLED=0 GOMAXPROCS=1 GOGC=50 go build -p 1 -ldflags "-s -w -X main.commit=$COMMIT" -o /app .

FROM scratch
COPY --from=build /app /app
USER 65534
ENTRYPOINT ["/app"]
