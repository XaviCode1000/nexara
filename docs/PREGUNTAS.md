# Preguntas y pendientes

24 de diciembre de 2026 · **Nada de esto impide empezar la tarea H1-01.** Al cerrar una, su respuesta pasa a [DECISIONS.md](DECISIONS.md).

1. [Solo tú puedes decidirlo](#1-solo-tú-puedes-decidirlo) · 2. [Archivos que faltan](#2-archivos-que-faltan) · 3. [Qué falta probar](#3-qué-falta-probar) · 4. [Terceros](#4-terceros)

---

## 1. Solo tú puedes decidirlo

### Pronto

| # | Pregunta | Recomiendo | Mientras tanto |
|---|---|---|---|
| **P-1** | **¿Qué GPS tienes, y cuántos sensores?** | Decírmelo ya: abre las pruebas reales | Simulador |
| **P-3** | ¿Android o PC con Bluetooth para ver el EYE? | Uno de los dos. En iPhone no se ve la MAC | — |

### Antes del piloto

| # | Pregunta | Recomiendo | Por qué |
|---|---|---|---|
| **P-4** | ¿Ponemos un **tope absoluto** a la sesión? Hoy se renueva sin fin mientras se use | **Sí, 90 días** | Contradice en parte lo que aceptaste. NIST recomienda 30 días en total, y OWASP pide fijar un tope y justificarlo. Con 90, se vuelve a entrar cuatro veces al año |
| **P-5** | ¿Segundo factor **siempre** para la cuenta de soporte? | **Sí, solo para ella** | Ve a todos los clientes. Una sesión robada bastaría para leerlo todo |
| **P-6** | Al compartir un activo, ¿la otra empresa ve también lo **anterior** a la fecha de inicio? | **No** | Hoy sí lo ve. Es un cambio en una función |
| **P-7** | ¿Los 30 días son sin uso, el segundo factor vale 12 h, y las alertas sirven igual en farmacia y alimentación? (S-08, S-09, S-10) | Sí a las dos primeras; la tercera, con datos del piloto | Los puse yo |
| **P-8** | ¿Quién será el delegado de protección de datos? | Preguntar a un asesor si te obliga | Ley 25-11, art. 41 bis |

### Antes del primer cliente que pague

| # | Pregunta | Recomiendo |
|---|---|---|
| **P-9** | ¿Quién mantiene esto si tú no puedes? | Una segunda persona con acceso y el manual. El pliego exige servicio 24/7 (anexo D, art. 21.3) |
| **P-10** | ¿Cuánto tiempo se guardan datos de quien no paga? | 60 días y aviso. Hoy: sin plazo |
| **P-11** | ¿Un distribuidor ve a sus clientes sin permiso de ellos? | No: que cada cliente lo autorice. Hace falta antes de encender la jerarquía |

---

## 2. Archivos que faltan

| Archivo | Situación | Efecto |
|---|---|---|
| **ZIP de entrada** | No estaba. Trabajé con los 98 archivos del espacio de trabajo | Ninguno |
| **`AGENTS.md`** | No estaba. **Por eso no existe `AGENTS_AUDITORIA.md`**: no he inventado su contenido | El [AGENTS.md](../AGENTS.md) nuevo es mío. Si aportas el antiguo, lo comparo |
| **`Dossier_Teltonika_EYE_GPS.pdf`** | No estaba | Lo que se dice de él sigue sin comprobar (S-05) |

---

## 3. Qué falta probar

### Requiere hardware, en este orden

| # | Prueba | Si sale mal |
|---:|---|---|
| 1 | Modelo, firmware y memoria. El EYE pide Codec 8E y firmware 03.27.07 o posterior | Otro GPS |
| 2 | **Sin ACK, con el parámetro 1004 = 1:** ¿reenvía?, ¿cuándo?, ¿los mismos bytes? | **Cae la garantía de no perder datos** |
| 3 | Tras un `00`: ¿conserva los datos?, ¿cuándo reintenta? | Aceptar IMEI desconocidos en cuarentena |
| 4 | 2 h sin red: orden de llegada y tamaño de los lotes. De fábrica envía primero lo más nuevo | Ajustar la espera antes de evaluar lo tardío |
| 5 | EYE en modo MAC: valores, errores y qué pasa al alejarlo | Revisar el decodificador |
| 6 | **EYE en el remolque cerrado y cargado, con el GPS en la cabina** | GPS en el remolque; cambia el coste |
| 7 | ¿Se lee a distancia la configuración de ranuras? | Comprobación manual |
| 8 | Modo Nombre con el parámetro 15 y dos remolques juntos | Máximo 4 sensores |
| 9 | GPS en reposo: ¿sigue leyendo?, ¿cuántos datos gasta? | Falsos «sin datos» |

Los valores de fábrica importan: *Open link timeout* 300 s, *Response timeout* 30 s, *ACK Type* 1. **Anótalos antes de cambiar nada.**

### Decidido sin probar

| Qué | Cuándo se prueba |
|---|---|
| `<bdi>` en Chrome, Firefox y Safari | H1-16 |
| Etiquetas árabes de MapLibre | H1-19 |
| Todo lo de la API, los procesos y la interfaz React | Su tarea |
| Tramas con cuatro sensores: cuánto baja el ritmo | H1-09 |
| Segundo servidor, copias y restauración | Piloto |
| El árabe de los textos: lo escribí yo | Persona nativa, antes del piloto |
| Accesibilidad con lector de pantalla | Antes del piloto |
| `mise install` en una máquina limpia | Al primer clon con mise instalada |
| Windows y macOS | No son el entorno del proyecto: se programa en Fedora 45 (DL-39) |

---

## 4. Terceros

| A quién | Pregunta | Qué cambia |
|---|---|---|
| **ARPCE** | ¿El proveedor de software necesita autorización propia? | A quién vender primero |
| **ARPCE** | ¿El TLS del GPS y el de la web necesitan trámite? | Seguridad del canal |
| **ARPCE** | ¿La decisión 03/2026 obliga a guardar el NIN y a separar la base de abonados? Así lo leo | Alta de clientes |
| **ARPCE** | Homologación de los GPS. No localicé el texto vigente | Importarlos |
| **Asesor legal** | ¿El historial de temperatura es «documento» a guardar 5 años? ¿Hay reglamento del diario de accesos? | Plazos |
| **Operadora** | Precio de SIM M2M y red privada (APN) | Coste y autenticación del GPS |
| **Distribuidor farmacéutico** | ¿Vale un sensor sin EN 12830? | Vender o no a farmacia |
