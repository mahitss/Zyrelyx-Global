FROM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod ./
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/suturehook ./cmd/suturehook

FROM alpine:3.21
RUN apk add --no-cache ca-certificates wget \
    && adduser -D -H -u 65532 app
COPY --from=build /out/suturehook /usr/local/bin/suturehook
USER app
EXPOSE 8080
ENTRYPOINT ["suturehook"]
