# Dashboard de oh-my-wallet

El dashboard necesita el CRUD y GET /api/v1/balance. Ejecutá estos comandos desde la carpeta frontend con Node 26.

```sh
npm ci
npm test
npm run build
npm run dev
```

Vite reenvía `/api` a `http://127.0.0.1:8080`. Configurá `OMW_API_URL` en el proceso de Vite si la API está en otra dirección. Usá el dashboard solo en un entorno privado mientras el usuario esté fijo. El gráfico sigue los precios cargados de un instrumento en una única moneda. No representa rentabilidad.
