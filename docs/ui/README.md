# Diseño de oh-my-wallet

Seguimiento en el [issue #9](https://github.com/cassa10/oh-my-wallet/issues/9). Las maquetas usan datos ficticios.

## Identidad visual

El tema predeterminado usa fondo azul marino y texto claro. El azul brillante destaca la navegación activa, las acciones principales y la evolución del patrimonio. El verde indica ganancias y el rojo, pérdidas. Los rendimientos también muestran el signo para que se puedan interpretar sin depender del color.

[Escritorio](#escritorio) · [Celular](#celular) · [Criterios de análisis](#análisis)

Abrí cada miniatura para verla en tamaño completo. El resumen y el login de escritorio son las referencias aprobadas. Las demás vistas y el acceso a Análisis son propuestas para revisar.

## Escritorio

La navegación lateral da acceso a las secciones. La vista avanzada permite comparar posiciones y empresas en tablas.

| **Inicio de sesión** | **Resumen** |
| --- | --- |
| [![Inicio de sesión en PC](desktop/login.png)](desktop/login.png) | [![Resumen en PC](desktop/resumen.png)](desktop/resumen.png) |
| **Registrar compra** | **Portafolio** |
| [![Registrar compra en PC](desktop/compra.png)](desktop/compra.png) | [![Portafolio en PC](desktop/portafolio.png)](desktop/portafolio.png) |
| **Peso por tipo** | **Seguimiento de acciones** |
| [![Peso por tipo en PC](desktop/analisis.png)](desktop/analisis.png) | [![Seguimiento de acciones en PC](desktop/seguimiento.png)](desktop/seguimiento.png) |
| **Movimientos** | **Gastos** |
| [![Movimientos en PC](desktop/movimientos.png)](desktop/movimientos.png) | [![Gastos en PC](desktop/gastos.png)](desktop/gastos.png) |
| **Liquidez** | **Configuración** |
| [![Liquidez en PC](desktop/liquidez.png)](desktop/liquidez.png) | [![Configuración en PC](desktop/configuracion.png)](desktop/configuracion.png) |

## Celular

Desde **Inicio** se consulta el disponible y se registra una compra. **Cartera** muestra el portafolio y **Análisis** reúne las dos pestañas. **Más** agrupa Movimientos, Gastos, Liquidez y Configuración. El login queda fuera de la navegación.

En Seguimiento, cada tarjeta mantiene los seis datos de la tabla de escritorio. La divisa acompaña a los precios. Las diez vistas usan el tema oscuro. La [referencia del tema claro](https://github.com/cassa10/oh-my-wallet/blob/ba9a1c8ad182a047e2c9eb6c09400262d4d2c29e/docs/ui/movil.png) se conserva en el historial.

| **Inicio de sesión** | **Resumen** | **Registrar compra** | **Portafolio** | **Peso por tipo** |
| --- | --- | --- | --- | --- |
| [![Inicio de sesión en celular](mobile/login.png)](mobile/login.png) | [![Resumen en celular](mobile/resumen.png)](mobile/resumen.png) | [![Registrar compra en celular](mobile/compra.png)](mobile/compra.png) | [![Portafolio en celular](mobile/portafolio.png)](mobile/portafolio.png) | [![Peso por tipo en celular](mobile/analisis.png)](mobile/analisis.png) |
| **Seguimiento de acciones** | **Movimientos** | **Gastos** | **Liquidez** | **Configuración** |
| [![Seguimiento de acciones en celular](mobile/seguimiento.png)](mobile/seguimiento.png) | [![Movimientos en celular](mobile/movimientos.png)](mobile/movimientos.png) | [![Gastos en celular](mobile/gastos.png)](mobile/gastos.png) | [![Liquidez en celular](mobile/liquidez.png)](mobile/liquidez.png) | [![Configuración en celular](mobile/configuracion.png)](mobile/configuracion.png) |

## Análisis

### Peso por tipo

De los USD 45.000 invertidos, USD 9.000 corresponden a acciones directas. Ese importe representa el 20 % del portafolio y el 100 % de esta pestaña. La propuesta separa los CEDEARs y asigna un único tipo editable a cada empresa para evitar duplicaciones. Al filtrar por plataforma, se recalculan los pesos sobre las acciones visibles.

![Acciones Pilares 50 %, Large Cap 30 %, Mid Cap 15 % y Small Cap 5 %](desktop/analisis.png)

### Seguimiento acciones

Se pueden seguir empresas aunque no estén en cartera. La propuesta permite editar el objetivo en la divisa de cotización.

![Empresa, precio actual, objetivo a cinco años, divisa, retorno anual esperado y variación de 52 semanas](desktop/seguimiento.png)

- **Retorno anual esperado** = `((objetivo / precio actual)^(1/5) − 1) × 100`. Es un escenario sin dividendos basado en el objetivo personal.
- **Variación de 52 semanas** = `(precio actual / precio de hace 52 semanas − 1) × 100`. Se propone comparar precios en la misma divisa y ajustados por desdoblamientos.
- Si falta un dato necesario o el divisor es cero, mostrar «Sin datos».

## De la compra al saldo disponible

En [Registrar compra](desktop/compra.png), un gasto de USD 85 baja el disponible de USD 2.485 a USD 2.400. Al guardarlo aparece en [Movimientos](desktop/movimientos.png) y en [Gastos](desktop/gastos.png) como pagado. [Liquidez](desktop/liquidez.png) descuenta del saldo líquido de USD 3.250 únicamente los USD 790 de gastos fijos y USD 60 de suscripciones pendientes.

En [Configuración](desktop/configuracion.png) se eligen tema, detalle en PC, USD, ARS o ambas monedas y referencia MEP, CCL o Cable. Las maquetas anticipan funciones futuras como gastos variables, cuotas, importación CSV y proyección a doce meses.
