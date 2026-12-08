# Build stage: compile the static Go binary.
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tabiri-web ./cmd/web

# Runtime stage: distroless static image with the binary and runtime assets.
# The app resolves ui/ and content/ relative to the working directory and
# listens on Cloud Run's PORT (default 8080 there, 4000 locally).
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/tabiri-web /app/tabiri-web
COPY ui/ /app/ui/
COPY content/ /app/content/
USER nonroot
ENTRYPOINT ["/app/tabiri-web"]
