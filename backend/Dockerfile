FROM golang:1.25.5-alpine AS build
WORKDIR /app
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server ./cmd/server && CGO_ENABLED=0 go build -trimpath -o /migrate ./cmd/migrate && CGO_ENABLED=0 go build -trimpath -o /staff-admin ./cmd/staff-admin && CGO_ENABLED=0 go build -trimpath -o /privacy-maintenance ./cmd/privacy-maintenance && CGO_ENABLED=0 go build -trimpath -o /telegram-dispatch ./cmd/telegram-dispatch && CGO_ENABLED=0 go build -trimpath -o /catalog-import ./cmd/catalog-import
FROM alpine:3.22
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 app
COPY --from=build /server /usr/local/bin/server
COPY --from=build /migrate /usr/local/bin/migrate
COPY --from=build /staff-admin /usr/local/bin/staff-admin
COPY --from=build /privacy-maintenance /usr/local/bin/privacy-maintenance
COPY --from=build /telegram-dispatch /usr/local/bin/telegram-dispatch
COPY --from=build /catalog-import /usr/local/bin/catalog-import
USER app
EXPOSE 8080
CMD ["server"]
