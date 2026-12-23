FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod *.go skills.txt ./
RUN CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /cv-reader .
# The model (MIT licence), pinned: a different file stops the build.
ADD --checksum=sha256:ec38e8da142596baa913124ae50550de284b6916bf59577ef2f0cb9660c2f514 https://huggingface.co/CompendiumLabs/bge-small-en-v1.5-gguf/resolve/d32f8c040ea3b516330eeb75b72bcc2d3a780ab7/bge-small-en-v1.5-q8_0.gguf /model.gguf

# Only the program (23 MB): the official image is over 1 GB to download.
FROM ubuntu:26.04 AS llama
ADD --checksum=sha256:0e6edff6d2ca850c88bbfe83fa48c22886717be9ea0a80b22c8e6a035e92d42a https://github.com/ggml-org/llama.cpp/releases/download/b13656/llama-b13656-bin-ubuntu-x64.tar.gz /llama.tar.gz
RUN mkdir /app && tar -xzf /llama.tar.gz -C /app --strip-components=1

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
