FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /easyfunlearning ./cmd/easyfunlearning

# No /data here: the server refuses to start without the storage mount.
FROM scratch
COPY --from=build /easyfunlearning /easyfunlearning
# Owner that Dokku's storage:create gives the mount (--chown herokuish).
USER 32767:32767
EXPOSE 5000
CMD ["/easyfunlearning"]
