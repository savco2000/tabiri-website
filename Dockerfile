# Build stage: compile the static Go binary.
FROM golang:1.27.4@sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tabiri-web ./cmd/web

# Runtime stage: distroless static image with the binary and runtime assets.
# The app resolves ui/ and content/ relative to the working directory and
# listens on Cloud Run's PORT (default 8080 there, 4000 locally).
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
WORKDIR /app
COPY --from=build /out/tabiri-web /app/tabiri-web
COPY ui/ /app/ui/
COPY content/ /app/content/
USER nonroot
ENTRYPOINT ["/app/tabiri-web"]
