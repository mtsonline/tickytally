# Tickytally: ein Go-Programm, Frontend eingebettet. Läuft als Nicht-root ohne Shell.
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /tickytally ./cmd/tickytally

FROM gcr.io/distroless/static-debian13:nonroot
LABEL org.opencontainers.image.licenses="Apache-2.0" org.opencontainers.image.source="https://github.com/mtsonline/tickytally"
COPY --from=build /tickytally /tickytally
COPY LICENSE /LICENSE
EXPOSE 8080
USER nonroot:nonroot
HEALTHCHECK NONE
ENTRYPOINT ["/tickytally"]
CMD ["serve"]
