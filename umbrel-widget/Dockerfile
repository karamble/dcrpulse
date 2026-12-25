FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS=linux
ARG TARGETARCH
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -o /dcrpulse-widget .

FROM alpine:latest
RUN apk --no-cache add ca-certificates
COPY --from=build /dcrpulse-widget /dcrpulse-widget
USER 1000:1000
EXPOSE 3000
ENTRYPOINT ["/dcrpulse-widget"]
