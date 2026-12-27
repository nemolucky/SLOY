FROM golang:1.26.12-alpine AS build
ENV GOTOOLCHAIN=local
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /server ./cmd/server
RUN CGO_ENABLED=0 go build -trimpath -o /migrate ./cmd/migrate

FROM alpine:3.22
WORKDIR /app
COPY --from=build /server .
COPY --from=build /migrate .
COPY migrations ./migrations
USER 65532:65532
ENV HTTP_ADDR=:8080
EXPOSE 8080
ENTRYPOINT ["/app/server"]
