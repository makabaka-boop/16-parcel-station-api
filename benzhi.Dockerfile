FROM golang:1.23
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build ./...
ENV DATA_DIR=/data PORT=8121
VOLUME ["/data"]
EXPOSE 8121
CMD ["bash"]
