# oh-my-wallet

App personal de finanzas: portafolio, cotizaciones (ARS, USD MEP/CCL, cripto) y balance en ambas monedas.

Estado: en construcción. Instrucciones para agentes y convenciones en [AGENTS.md](AGENTS.md).

## Stack
- Backend: Go, PostgreSQL
- Frontend: React, TypeScript, Vite

## Balance ARS/USD

`GET /api/v1/balance` devuelve `positions`, `cash`, `fx`, `totals` y `missing`. Los importes son strings decimales. Los totales se agrupan por `oficial`, `mep`, `ccl` y `cripto`. Por ejemplo, `totals.mep.usd` es el patrimonio en dólares MEP.

- Cada plataforma mantiene sus propias posiciones. Las compras y ventas modifican las tenencias. Si mezclan monedas, el costo medio queda en `null` hasta cerrar la posición. Una sobreventa devuelve 422.
- Registrá la caja por separado. Depósitos, dividendos y cupones suman cantidad × precio. Retiros y comisiones restan. Para un importe directo usá cantidad 1.
- Se utiliza el último precio unitario guardado de cada activo en su moneda de cotización. Para convertir dólares a pesos se multiplica por compra. Para convertir pesos a dólares se divide por venta. La respuesta incluye fuente y fecha. No se reemplazan cotizaciones faltantes con snapshots históricos.
- Si falta un precio, el detalle identifica el activo y la plataforma. Un total imposible de calcular vale `null`. Una cartera vacía vale cero.

## MCP de Codex para desarrollo local

Abrí la raíz como proyecto de confianza después de revisar [la configuración](.codex/config.toml).
Instalá la CLI de [CodeGraph](https://github.com/colbymchenry/codegraph) en el PATH
(versión probada 1.6.2). En PowerShell, desde la raíz:

```powershell
$env:DO_NOT_TRACK = "1"
codegraph init
codegraph status
codex mcp list
```

El índice queda en `.codegraph/` y se puede regenerar con `codegraph index`.
No hace falta ejecutar `codegraph install` ni registrar servidores globales.

Playwright MCP queda desactivado mientras no haya frontend. Cuando exista una web
en Docker, reemplazá `miapp-web-1` por su contenedor en el TOML, cambiá
`enabled` a `true` y levantá la web antes de abrir Codex. Usá
`http://localhost:<puerto-interno>` desde el navegador aislado y datos de prueba.

## Fuentes de datos

Las cotizaciones las obtiene un job programado; los requests de usuario no llaman a las fuentes.

- [DolarApi](https://dolarapi.com): fuente principal, citar DolarApi.
- [ArgentinaDatos](https://argentinadatos.com)
- [Bluelytics](https://bluelytics.com.ar): datos bajo CC BY 4.0 (fuente: https://bluelytics.com.ar/acerca), citar Bluelytics. Aporta solo blue.

Orden de fallback por tipo de cotización: dolarapi → bluelytics → argentinadatos. En esta app, Bluelytics solo aporta blue. Los nombres en minúscula (`dolarapi`, `bluelytics`, `argentinadatos`) son el valor `source` guardado en la base.

Frecuencia: el job consulta al arrancar y luego cada `OMW_FX_INTERVAL` (default `12h`). Tras un fallo, reintenta a 30 min, 1 h, 2 h y 4 h (con hasta 10% de jitter); máximo 4 reintentos por ciclo. El intervalo se cuenta desde que termina el ciclo, reintentos incluidos. Si un tipo no tiene cotización en ninguna fuente, cuenta como fallo. DolarApi y ArgentinaDatos sugieren una consulta por serie cada 3 horas ([DolarApi](https://dolarapi.com/docs/uso.html), [ArgentinaDatos](https://argentinadatos.com/docs/uso.html)). Sin verificar: la frecuencia de Bluelytics.

`OMW_FX_PROVIDERS`: `off` es el default; en dev, `docker-compose.dev.yml` fija mock; `real` consulta las fuentes; para activarlo, `OMW_FX_PROVIDERS=real`; `mock` genera valores fijos de prueba con `source=mock`. No son cotizaciones reales. Advertencia: `mock` escribe en la base con `source=mock`, y la lectura de la última cotización no filtra por fuente; no usarlo fuera de dev; no reutilizar una base con filas mock para `real`. Un valor inválido en `OMW_FX_PROVIDERS` u `OMW_FX_INTERVAL` (no parseable, o `OMW_FX_INTERVAL` menor a 6h) impide arrancar la API; 6h es el intervalo mínimo.

Sin verificar: mapeo `bolsa`=MEP y `contadoconliqui`=CCL de DolarApi.

Para ArgentinaDatos, el mapeo sí está confirmado en su doc: https://argentinadatos.com/docs/operations/get-cotizaciones-dolares-casa.md

Sin verificar: los términos de las fuentes subyacentes que DolarApi y ArgentinaDatos agregan.
