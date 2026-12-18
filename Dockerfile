FROM node:24.21.0 AS frontend
WORKDIR /frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM golang:1.27.1 AS go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN mkdir -p /out \
    && CGO_ENABLED=0 go build -trimpath -o /out/api ./cmd/api \
    && CGO_ENABLED=0 go build -trimpath -o /out/refresh ./cmd/refresh

FROM python:3.14-slim AS runtime
WORKDIR /app

COPY requirements.txt ./
RUN python -m venv /app/.venv \
    && /app/.venv/bin/pip install --no-cache-dir -r requirements.txt \
    && /app/.venv/bin/python -m nltk.downloader -d /app/nltk_data wordnet wordnet_ic

COPY --from=go-build /out/api /app/api
COPY --from=go-build /out/refresh /app/refresh
COPY --from=frontend /frontend/dist /app/frontend/dist
COPY internal/database/resnik.py /app/internal/database/resnik.py

RUN groupadd --gid 10001 appuser \
    && useradd --uid 10001 --gid appuser --create-home appuser \
    && chown -R --no-dereference appuser:appuser /app

ENV PYTHON_BIN=/app/.venv/bin/python \
    NLTK_DATA=/app/nltk_data \
    FRONTEND_DIR=/app/frontend/dist \
    FEED_REFRESH_CRON=true \
    PORT=6767

USER appuser
EXPOSE 6767
CMD ["/app/api"]
