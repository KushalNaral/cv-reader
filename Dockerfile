FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod *.go skills.txt ./
RUN CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /cv-reader .
# The model (MIT licence), pinned: a different file stops the build.
ADD --checksum=sha256:ec38e8da142596baa913124ae50550de284b6916bf59577ef2f0cb9660c2f514 https://huggingface.co/CompendiumLabs/bge-small-en-v1.5-gguf/resolve/d32f8c040ea3b516330eeb75b72bcc2d3a780ab7/bge-small-en-v1.5-q8_0.gguf /model.gguf

FROM ghcr.io/ggml-org/llama.cpp@sha256:f023d5250214d4f28efa3edba6d095d8fe60cd8717d18f195135bf51827c4170 AS llama

FROM ubuntu:26.04
RUN apt-get update && apt-get install -y --no-install-recommends poppler-utils tesseract-ocr tesseract-ocr-eng libgomp1 libssl3t64 libstdc++6 && rm -rf /var/lib/apt/lists/*
COPY --from=llama /app /opt/llama
COPY --from=build /cv-reader /usr/local/bin/cv-reader
COPY --from=build --chmod=644 /model.gguf /opt/model.gguf
RUN install -d -o 1000 -g 1000 -m 700 /data
ENV LD_LIBRARY_PATH=/opt/llama LLAMA_SERVER=/opt/llama/llama-server MODEL_FILE=/opt/model.gguf DATA_DIR=/data
USER 1000
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s CMD ["cv-reader", "health"]
CMD ["cv-reader"]
