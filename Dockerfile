# Both of these run on the computer that builds, whatever the image is for.
FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web .
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /hoursettle ./cmd/hoursettle

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /hoursettle /hoursettle
# The fonts inside it have to come with their licences.
COPY --from=build /src/internal/invoicepdf/fonts/*.txt /licences/
ENV HOURSETTLE_ADDR=:8080
EXPOSE 8080
HEALTHCHECK --interval=30s --start-period=1m --start-interval=1s CMD ["/hoursettle", "healthcheck"]
ENTRYPOINT ["/hoursettle"]
