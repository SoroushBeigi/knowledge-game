FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY entity ./entity
COPY repository/mysql/db.go ./repository/mysql/
COPY repository/mysql/mysqlquestion ./repository/mysql/mysqlquestion
COPY cmd/questionworker ./cmd/questionworker
RUN CGO_ENABLED=0 go build -o /worker ./cmd/questionworker

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /worker /worker
USER 65532
ENTRYPOINT ["/worker"]
