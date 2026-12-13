# Diseño de oh-my-wallet

Seguimiento en el [issue #9](https://github.com/cassa10/oh-my-wallet/issues/9). Las maquetas usan datos ficticios.

## Identidad visual

El tema predeterminado usa fondo azul marino y texto claro. El azul brillante destaca la navegación activa, las acciones principales y la evolución del patrimonio. El verde indica ganancias y el rojo, pérdidas. Los rendimientos también muestran el signo para que se puedan interpretar sin depender del color.

## Galería

Abrí cada miniatura para verla en tamaño completo. El resumen y el login son las referencias aprobadas. Las demás vistas y el acceso a Análisis en el resumen son propuestas para revisar.

| Resumen | Portafolio | Movimientos |
| --- | --- | --- |
| [![Patrimonio y rendimiento](resumen.png)](resumen.png) | [![Posiciones por clase y plataforma](portafolio.png)](portafolio.png) | [![Historial por fecha y cuenta](movimientos.png)](movimientos.png) |
| **Gastos** | **Liquidez** | **Registrar compra** |
| [![Pagados y pendientes](gastos.png)](gastos.png) | [![Proyección y vencimientos](liquidez.png)](liquidez.png) | [![Impacto de una compra](compra.png)](compra.png) |
| **Análisis · Peso por tipo** | **Análisis · Seguimiento acciones** | **Configuración** |
| [![Distribución y detalle por empresa](analisis.png)](analisis.png) | [![Precios y objetivos](seguimiento.png)](seguimiento.png) | [![Tema, detalle y monedas](configuracion.png)](configuracion.png) |
| **Inicio de sesión** | **Celular** | |
| [![Email y contraseña sin registro](login.png)](login.png) | [![Resumen claro y oscuro y carga rápida](movil.png)](movil.png) | |

## Análisis

### Peso por tipo

De los USD 45.000 invertidos, USD 9.000 corresponden a acciones directas. Ese importe representa el 20 % del portafolio y el 100 % de esta pestaña. La propuesta separa los CEDEARs y asigna un único tipo editable a cada empresa para evitar duplicaciones. Al filtrar por plataforma, se recalculan los pesos sobre las acciones visibles.

![Acciones Pilares 50 %, Large Cap 30 %, Mid Cap 15 % y Small Cap 5 %](analisis.png)

### Seguimiento acciones

Se pueden seguir empresas aunque no estén en cartera. La propuesta permite editar el objetivo en la divisa de cotización.

![Empresa, precio actual, objetivo a cinco años, divisa, retorno anual esperado y variación de 52 semanas](seguimiento.png)

- **Retorno anual esperado** = `((objetivo / precio actual)^(1/5) − 1) × 100`. Es un escenario sin dividendos basado en el objetivo personal.
- **Variación de 52 semanas** = `(precio actual / precio de hace 52 semanas − 1) × 100`. Se propone comparar precios en la misma divisa y ajustados por desdoblamientos.
- Si falta un dato necesario o el divisor es cero, mostrar «Sin datos».

## De la compra al saldo disponible

En [Registrar compra](compra.png), un gasto de USD 85 baja el disponible de USD 2.485 a USD 2.400. Al guardarlo aparece en [Movimientos](movimientos.png) y en [Gastos](gastos.png) como pagado. [Liquidez](liquidez.png) descuenta del saldo líquido de USD 3.250 únicamente los USD 790 de gastos fijos y USD 60 de suscripciones pendientes.

La vista de [celular](movil.png) prioriza el resumen y la carga rápida. En [Configuración](configuracion.png) se eligen tema, detalle en PC, USD, ARS o ambas monedas y referencia MEP, CCL o Cable. Las maquetas anticipan funciones futuras como gastos variables, cuotas, importación CSV y proyección a doce meses.
