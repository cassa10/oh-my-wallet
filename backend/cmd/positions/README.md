# Tenencias de brokers

El comando local `positions` lee snapshots de tenencias. No crea compras, movimientos de caja ni registros en PostgreSQL. Guardá los archivos personales fuera del repositorio.

CSV UTF-8 común con coma como separador, punto decimal y fecha de cotización sin hora. Ejemplo ficticio:

```csv
platform,ticker,asset_type,quantity,currency,average_cost,market_price,quoted_at
Broker,AAA,cedear,2.5,ARS,4,10,2026-12-12
```

Se aceptan los tipos de activo del catálogo y monedas ARS o USD. Cada combinación de plataforma, ticker, tipo y moneda debe aparecer una sola vez. La comparación entre archivos detecta altas, bajas y diferencias de cantidad o costo medio. Los cambios de precio de mercado no alteran esa comparación.

En PowerShell, desde la raíz del repo, ubicá el XLSX como `entrada.xlsx` en una carpeta privada indicada en `$datos`. Usá un nombre de salida libre. Construí el comando en Docker y ejecutalo sin red.

```powershell
docker run --rm -v "$($PWD.Path)/backend:/src" -w /src golang:1.27.5 go build -o bin/positions ./cmd/positions
$opts = @('run','--rm','--network','none','-v',"$($PWD.Path)/backend/bin:/bin-omw:ro",'-v',"${datos}:/datos:ro",'golang:1.27.5','/bin-omw/positions')
if (Test-Path -LiteralPath "$datos/actual.csv") { throw "El archivo ya existe" }
docker @opts -balanz /datos/entrada.xlsx > "$datos/actual.csv"
docker @opts /datos/actual.csv
docker @opts -compare /datos/anterior.csv /datos/actual.csv
```

Usá PowerShell 7.4 o superior para preservar UTF-8 al redirigir la salida. El último comando requiere un CSV anterior. El conversor soporta la primera hoja del formato XLSX de Balanz documentado en [#4](https://github.com/cassa10/oh-my-wallet/issues/4), con texto directo en las celdas y fechas día/mes/año. Verifica el encabezado y concilia nominales × precio con valor actual a dos decimales. Si el broker informa precios por lote, normalizalos antes de importar. Para otro broker generá directamente el CSV común.

Para cargar estas tenencias como aperturas de la API, enviá el CSV a `POST /api/v1/openings/import` con `Content-Type: text/csv`; sin `?apply=true` solo simula. Decisiones en [ADR 0001](../../../docs/decisions/0001-tenencia-inicial-balanz.md).
