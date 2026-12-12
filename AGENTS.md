# AGENTS.md — oh-my-wallet

Fuente única de instrucciones para agentes (Claude Code, Codex, etc.). Mantener aquí; `CLAUDE.md` solo importa este archivo.

## Proyecto
App personal de finanzas (luego pareja y amigos). Portafolio (acciones de broker, CEDEARs, bonos, crypto por plataforma), balance ARS/USD (oficial, MEP, CCL, cripto), salarios vs inflación AR/EEUU. Sin login por ahora; diseñada para JWT a futuro.

## Stack
- Backend: Go (router `go-chi/chi/v5`), PostgreSQL, `pgx`, migraciones en `backend/migrations`.
- Frontend: React + TypeScript + Vite, `frontend/`.
- Versiones: solo LTS o estables con soporte activo. Verificar antes de agregar o actualizar (endoflife.date / docs oficiales).

## Estructura
- `backend/internal/domain`: entidades, puertos, lógica pura (sin imports de adapters).
- `backend/internal/usecase`: casos de uso.
- `backend/internal/adapter/{http,postgres,provider,crypto}`: adaptadores.
- `backend/cmd/api`: wiring.

## Reglas de dominio
- Montos y cotizaciones: `NUMERIC` en DB y `shopspring/decimal` en Go. Nunca `float`.
- Toda tabla de datos de usuario tiene `user_id`.
- Cada transacción guarda snapshot de cotizaciones del momento (oficial, MEP, CCL, cripto) y la plataforma.
- Datos sensibles se cifran a nivel app con AES-256-GCM (clave en `OMW_ENC_KEY`).

## Cotizaciones (anti-bloqueo)
- Preferir APIs públicas gratuitas. Mínimo 2 proveedores por tipo de dato cuando existan.
- Ningún request de usuario llama a una API externa: un job programado persiste en DB; la API y el front leen de DB.
- Todo proveedor pasa por: rate limiter, backoff con jitter, respeto de `Retry-After`, circuit breaker, fallback chain, y se registra `source`.
- Tests de proveedores con fixtures HTTP (`httptest`); nunca pegarle a una API real en tests.

## Comandos
Se completan al scaffoldear. Deben existir antes de cerrar un PR:
- `cd backend && go vet ./... && go test ./...`
- `cd frontend && npm ci && npm test && npm run build`
- `docker compose up` (Postgres + api + web)

## Git y PRs
- `main` protegida: no push directo. Todo cambio por PR con CI verde.
- Ramas cortas `feat/…`, `fix/…`, `chore/…`. Se borran al mergear.
- Commits en español o inglés, imperativo, un tema por commit.
- Nunca `--force` sobre `main`, nunca `--no-verify`.

## Seguridad y secretos
- Nunca commitear `.env*` (excepto `.env.example` sin valores reales), claves, tokens ni datos personales reales en fixtures.
- Revisar `git diff --staged` antes de commit. Agregar archivos por nombre, no `git add .`.

## Tests
- Lógica de dominio: tests unitarios obligatorios (posiciones, costo promedio, valuación ARS/USD, CEDEAR↔subyacente, liquidez).
- Cambios de lógica de cotización: test que reproduce el fallo antes del fix.

## Issues abiertos (futuro)
Importar CSV · login + JWT · deploy cloud · fase 2 (salarios, inflación, liquidez 12m) · APIs de brokers.
