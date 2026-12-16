# Built from the repository root (docker build -f backend/Dockerfile .), so later
# stages can reach other top-level directories.
FROM node:22 AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ .
RUN npm run build

FROM golang:1.27 AS build
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/belka ./cmd/belka

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/belka /belka
COPY --from=web /web/dist /web
ENV BELKA_WEB_DIR=/web
EXPOSE 8080
ENTRYPOINT ["/belka"]
