# the dashboard plus the docker cli it uses for rebuilds (docker compose)
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /dash .

FROM docker:29-cli
COPY --from=build /dash /usr/local/bin/dash
EXPOSE 8080
ENTRYPOINT ["dash", "-data", "/data"]
