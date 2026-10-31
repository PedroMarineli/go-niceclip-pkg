# go-niceclip-pkg 📦

Biblioteca compartilhada em Go puro (zero dependências externas / zero CGO) para todos os microsserviços da **NiceClip v4.0**.

## Módulos Inclusos
- `models/`: Contratos tipados com serialização híbrida (`camelCase` e `snake_case`) para Jobs, Clips, Legendas, Efeitos Visuais, Assets e Configurações.
- `store/`: Repositório persistente thread-safe com migração automática dos bancos JSON da v3 (`jobs_db.json`, `clips_db.json`, `assets_db.json`, `config.json`).
- `broker/`: Cliente Redis RESP nativo para filas KEDA (`BLPOP`/`RPUSH`/`LLEN`) e Pub/Sub em tempo real (`PUBLISH`/`SUBSCRIBE`), com fallback em memória.
- `ws/`: Servidor e Hub WebSocket RFC 6455 nativo agrupado por `job_id`.
- `media/`: Localizador defensivo de arquivos, `ffprobe` helper e servidor de streaming de vídeo HTTP 206 Partial Content (`Range`).

