# Both of these run on the computer that builds, whatever the image is for.
FROM --platform=$BUILDPLATFORM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web .
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /hoursettle ./cmd/hoursettle

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /hoursettle /hoursettle
# The fonts inside it have to come with their licences.
COPY --from=build /src/internal/invoicepdf/fonts/*.txt /licences/
ENV HOURSETTLE_ADDR=:8080
EXPOSE 8080
HEALTHCHECK --interval=30s --start-period=1m --start-interval=1s CMD ["/hoursettle", "healthcheck"]
ENTRYPOINT ["/hoursettle"]
