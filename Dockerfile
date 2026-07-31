# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/server ./cmd/server
# Pre-owned photos dir: a named volume mounted at /photos copies this ownership
# when the volume is first populated, so the nonroot server (uid 65532) can write.
RUN mkdir -p /out/photos && chown 65532:65532 /out/photos

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /server
COPY --from=build --chown=nonroot:nonroot /out/photos /photos
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/server"]
