# Resultados de pruebas propias (23-12-2026)

Datos de respaldo de la Fase 2. Se ejecutaron en una máquina de 2 CPU y 2 GB de RAM. **Son cifras orientativas: sirven para comparar opciones, no para dimensionar producción.** No intervino ningún GPS real.

## Cómo repetirlas
Python siempre con `uv` (cada script declara sus dependencias):
```
uv run teltonika_codec8e.py                      # generador contra el ejemplo oficial de Teltonika
uv run pg_medicion.py "<dsn>"                    # base vacía; salida completa en pg_medicion.log
psql "<dsn>" -f pg_variantes.sql                 # después de la anterior
uv run traccar_ack_test.py <puerto> "<parar pg>" "<arrancar pg>" "<dsn>" <segundos>
uv run traccar_ack_fallo_escritura.py <puerto> "<dsn>"
uv run validar_contrato.py                       # contrato JSON de DECISIONS_LOG.md
```

## 1. ¿Confirma Traccar 6.18.1 lo que no ha guardado? Sí
Tres registros enviados: R1 con la base sana, R2 durante el fallo y R3 tras repararla. Deberían acabar 3 filas.

| Configuración | Fallo provocado | ACK de R2 | Filas finales | Lectura |
|---|---|---|---|---|
| Por defecto | PostgreSQL parado 5 s | Inmediato | 3 | Confirmó antes de guardar, pero lo recuperó de memoria |
| Por defecto | PostgreSQL parado 90 s | Inmediato | **2** | **Pérdida confirmada al equipo** |
| Por defecto | La base rechaza la escritura | Inmediato | **2** | **Pérdida confirmada al equipo** |
| `server.delayAcknowledgement` | PostgreSQL parado 120 s | Llega tarde (más de 100 s) | **2** | **Pérdida.** Un equipo con timeout de 30 s probablemente ya habría reconectado y reenviado |
| `server.delayAcknowledgement` | La base rechaza la escritura | A los 3,1 s | **2** | **Pérdida confirmada al equipo** |

- El modo `delay` tardó unos 3 s por ACK también con la base sana. No investigué la causa.
- La primera prueba (caída de 5 s) contradecía mi lectura del código y me obligó a matizarla: **las caídas breves se recuperan**.
- `traccar_ack_test.py` vacía el socket antes de cada envío. Sin eso, el ACK atrasado de R2 parecía el de R3.

## 2. PostgreSQL 17.12, 200.000 posiciones y 800.000 lecturas, disco local ext4

| Medida | Resultado |
|---|---|
| Registro AVL sintético con 4 sensores EYE en modo MAC | 146 B |
| Paquete crudo (trama de 5 registros) | 872 B por trama, 174 B por registro |
| Posición con `jsonb` / con columnas tipadas | 387 B / **177 B** |
| Lectura de sensor con huella propia / sin ella | 180 B / **130 B** |
| Reenvío completo de 20.000 registros ya guardados | **0 duplicados**, 26.000 filas/s |
| Mismo equipo e instante, contenido distinto | Se conserva como registro aparte |
| Dato viejo sobre la posición actual | 0 filas tocadas |
| Una transacción por trama (guardar y confirmar) | p50 0,28 ms; p99 0,62 ms |
| Ruta de un día (1.440 puntos), sin RLS / con RLS | p50 0,52 / 0,56 ms |
| Consulta sin organización fijada | 0 filas (falla cerrado) |
| Borrar un mes: `DELETE` / `DROP` de partición | 0,52 s / 0,024 s |

### Dos trampas de RLS encontradas
1. **Las particiones no heredan RLS.** Con RLS solo en la tabla madre, el rol de la aplicación leyó **180.001 filas ajenas** consultando la partición directamente. Se corrige quitando permisos sobre las particiones o activando RLS en cada una; ambas comprobadas.
2. **RLS anula el índice espacial.** El operador `point <@ box` no es `LEAKPROOF`, así que se evalúa después de la política: 20.000 filas leídas para devolver 0, 4,3 ms frente a 0,18 ms. Lo probé con el tipo nativo `point`. [La documentación de PostgreSQL 18](https://www.postgresql.org/docs/18/rules-privileges.html) describe este efecto para cualquier operador que no sea `LEAKPROOF`. **La medida con PostGIS está `PENDIENTE DE VERIFICAR`.**

## 3. Mapa sin servicio externo
`pmtiles extract --dry-run` sobre la compilación de Protomaps del 23-12-2026. No se descargó ningún mapa; los límites son un recuadro, no la frontera.

| Zona | Zoom 0–14 | Zoom 0–15 |
|---|---|---|
| Argelia | 543 MB | 1,1 GB |
| Magreb | 1,0 GB | — |
| África | 6,8 GB | — |

## 4. Números en árabe
`Intl.NumberFormat('ar-DZ')` y `'ar-MA'` dan `12.345,6`, con cifras 0–9. `'ar-EG'` da `١٢٬٣٤٥٫٦`. Usar `ar` a secas o copiar un ejemplo egipcio mostraría cifras que el usuario magrebí no espera. Probado en Node.

## Límites
- Tramas generadas por mí. El generador reproduce byte a byte el ejemplo oficial 8E, pero **no prueba cómo se comporta un equipo real**: reenvíos, orden, reacción al `00` o registros corruptos.
- El perfil de 146 B supone 10 datos de vehículo y 5 por cada sensor, elegidos por mí. El tuyo dependerá de la configuración.
- Datos poco variados: comprimen e indexan mejor que los reales.
