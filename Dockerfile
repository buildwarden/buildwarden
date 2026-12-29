FROM golang:1.26-bookworm

ARG GOPROXY=direct
ARG GONOSUMCHECK=*
ARG GONOSUMDB=*

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY bootstrap bootstrap
COPY collector collector
COPY driver driver
COPY internal internal
COPY ledger ledger
COPY relaycfg relaycfg

RUN CGO_ENABLED=0 go build -o /out/warden ./cmd/warden/

RUN warden-io post /out/warden
