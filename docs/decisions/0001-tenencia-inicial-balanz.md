# 0001. Tenencia inicial desde archivo de broker

Estado: aceptada · Issue: #27

## Contexto

Para empezar a usar la app hay que cargar las tenencias que ya existen en un broker (Balanz, hoy). No hay historial de compras cargado, así que no se pueden reconstruir las operaciones pasadas ni el tipo de cambio de cada una. El archivo común que produce `backend/cmd/positions` trae una fila por plataforma, ticker, tipo y moneda, con cantidad, costo promedio, precio de mercado y fecha de cotización.

Hay que poder volver a importar ese archivo más adelante y conciliarlo con lo que ya está guardado y con las compras y ventas que el usuario registró después.

## Decisión

1. **Tabla `opening_positions`** (migración `00004`): `user_id`, `platform_id` con FK compuesta a `platforms (id, user_id)`, `asset_id`, `quantity > 0`, `average_cost` nullable (`>= 0`), `cost_currency` (ARS o USD), `as_of` (DATE), `source` y `UNIQUE (user_id, platform_id, asset_id)`.
2. **Identidad.** Una posición es (usuario, plataforma, activo). La plataforma se busca por nombre exacto (sin espacios de los extremos) entre las del usuario. Si dos plataformas comparten nombre, la fila queda sin resolver. El activo se busca en el catálogo por (ticker, tipo, moneda). Lo que no se encuentra se reporta y nunca se crea: si hay algo sin resolver, el import no escribe nada.
3. **Saldo.** La apertura es el primer lote de compra, con costo `average_cost` y fecha `as_of`. Las compras y ventas posteriores se aplican encima. Si el costo es NULL, el costo medio queda desconocido hasta que se venda todo el lote.
4. **Conciliación.** Se compara el archivo con la apertura guardada y con las compras y ventas posteriores:
   - Sin apertura guardada: alta.
   - Hay una compra o venta con día igual o anterior a `as_of`: conflicto. Los días se cuentan en hora de Argentina (ART), no en UTC.
   - Misma cantidad y mismo costo, sin movimientos posteriores: sin cambios.
   - Cantidad o costo distintos, sin movimientos posteriores: reemplazo de la apertura (nuevos `as_of`, cantidad y costo).
   - Con movimientos posteriores: si la cantidad del archivo coincide con la apertura más las compras y ventas hasta la fecha del archivo, sin cambios; si no coincide, diferencia. Los movimientos posteriores a esa fecha no entran en la comparación.
   - Apertura guardada que no aparece en el archivo, en una plataforma que sí aparece: se reporta como faltante y no se borra.
   - El precio de mercado nunca es una diferencia. Se guarda en `prices` con `source = balanz` y `quoted_at = as_of`, con upsert, así que reimportar es idempotente.
   - Una diferencia, una fila sin resolver o un conflicto bloquea toda escritura, aunque se pida aplicar.
   - La API es `POST /api/v1/openings/import` con `text/csv` (máximo 1 MiB). Sin `?apply=true` es una simulación.
   - Una compra o venta registrada con día (ART) igual o anterior al `as_of` de una apertura del mismo activo en la misma plataforma se rechaza con 409.

**Fuera de alcance:** no se infieren compras históricas; las aperturas no llevan snapshot de tipos de cambio; no hay ajustes automáticos; no se crean plataformas ni activos.

## Casos

Datos ficticios (activo AAA, apertura de 10 unidades a costo 4, `as_of` = 2026-12-01).

| Caso | Estado previo | Archivo | Resultado |
|------|---------------|---------|-----------|
| C1 | Sin apertura | 10 AAA a 4 | Alta |
| C2 | Apertura 10 AAA a 4 | 10 AAA a 4 (precio de mercado distinto) | Sin cambios |
| C3 | Apertura 10 AAA a 4, sin movimientos | 12 AAA a 4 | Reemplazo |
| C4 | Apertura 10 AAA a 4, venta de 3 posterior | 7 AAA, fechado después de la venta | Sin cambios; el saldo queda en 7 |
| C5 | Igual que C4 | 8 AAA, fechado después de la venta | Diferencia; no escribe |
| C6 | Aperturas de AAA y BBB en la misma plataforma | Solo AAA | BBB reportada como faltante; no se borra |
| C7 | Sin apertura | CCC, no está en el catálogo | Error bloqueante; no escribe |
| C8 | Apertura 10 AAA a 4 y venta el mismo día del `as_of` | 10 AAA a 4 | Conflicto; no escribe |
| C9 | Apertura 10 AAA a 4, sin movimientos | 10 AAA a 5 | Reemplazo |

## Limitaciones

- Las FK no tienen cascada: una plataforma o un activo con apertura no se puede borrar (`ErrConflict`), y todavía no hay endpoint para borrar aperturas.
- Una posición vendida por completo sigue apareciendo como faltante (`missing_in_file`) mientras el broker no la liste y su apertura siga guardada. El saldo no la muestra.
- Las decisiones de importación se leen fuera de la transacción de escritura. Con un solo usuario no hay carrera práctica; revisar al tener varios usuarios.
- Una compra o venta con día igual o anterior al `as_of` bloquea el import. Hay que corregirla a mano antes de importar.
