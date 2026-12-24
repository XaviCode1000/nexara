# Qué se construye

24 de diciembre de 2026 · Cómo: [ARCHITECTURE.md](ARCHITECTURE.md) · En qué orden: [BACKLOG.md](BACKLOG.md) · Por qué: [DECISIONS.md](DECISIONS.md)

**En una frase:** una empresa de transporte ve dónde están sus vehículos y a qué temperatura va la carga, y puede fiarse de lo que ve.

**La promesa que no se rompe:** el sistema nunca presenta un dato viejo, dudoso o perdido como si fuera actual y correcto.

---

## 1. Para quién

| Persona | Necesita | No necesita |
|---|---|---|
| **Gestor de flota** (el cliente) | Ver posición y temperatura, recibir un aviso útil, demostrar qué pasó | Configurar el GPS |
| **Dueño de un remolque ajeno** | Ver la temperatura de su sensor. La posición, solo con permiso | Ver el resto de la flota |
| **Instalador** | Saber si el sensor funciona antes de irse | Ver el histórico |
| **Soporte** (la plataforma) | Entrar con un motivo escrito y dejar rastro | Modificar datos del cliente |

Primer mercado: Argelia. Idiomas: francés, árabe e inglés.

---

## 2. Los tres alcances

| | **Hito 1** | **Piloto** | **Vendible** |
|---|---|---|---|
| **Pregunta que responde** | ¿Funciona la cadena entera? | ¿Aguanta con un cliente real? | ¿Alguien paga por ello? |
| **GPS** | Simulado | Real | Real |
| **Dónde corre** | Tu ordenador | Dos servidores en Argelia | Igual |
| **Quién lo usa** | Tú | Un cliente, con acompañamiento | Varios clientes |
| **Bloqueado por** | Nada | GPS y EYE reales | Piloto y autorización de ARPCE |

Un alcance no empieza hasta que el anterior cumple su criterio de salida.

---

## 3. Hito 1: la cadena completa, en local

> simulador → recepción con ACK tras guardar → decodificador → base de datos → API aislada → mapa y sensor → una regla con su alerta

### Entra

| # | Función | Aceptación |
|---|---|---|
| 1 | Simulador con varios GPS y sensores | Reproduce corte de red, error de sensor, repetidos y pings |
| 2 | Recepción Teltonika 8E por TCP | Todo lo confirmado está guardado, también tras un corte brusco |
| 3 | Temperatura y posición por activo | Cada dato lleva la hora de medición y la de llegada |
| 4 | Entrar y salir | Sesión revocable de 30 días |
| 5 | Lista, mapa y ficha en FR, AR y EN | Se lee la temperatura sin tocar nada. La lista funciona sin mapa |
| 6 | Una regla: temperatura fuera de rango | 10 min para abrir, 10 min para cerrar, 0,5 °C de margen |
| 7 | Alerta dentro de la aplicación | «Me ocupo» guarda quién y cuándo |
| 8 | Dos empresas a la vez | Ninguna ve nada de la otra, por ninguna vía |

### No entra
Correo y SMS, segundo factor, exportar, geocercas, viajes, informes, alta de clientes por pantalla, Codec 8, humedad y puerta, servidores en la nube.

### Está hecho cuando
Un solo comando arranca todo con 10 GPS y 2 empresas y comprueba, sin intervención:
1. Cero datos confirmados perdidos tras parar la base y tras matar la recepción.
2. Dos horas sin red: el histórico se completa y el estado actual no retrocede.
3. Una rotura de frío de 30 min produce **una** alerta; una puerta abierta 3 min, **ninguna**.
4. La empresa B recibe «no existe» al pedir cualquier cosa de la empresa A.

---

## 4. Piloto: un cliente real

**Requisito previo, no negociable:** las nueve [pruebas con el GPS real](PREGUNTAS.md#3-qué-falta-probar). Si el GPS no reenvía lo que no se le confirma, cae la garantía central.

| Área | Qué se añade |
|---|---|
| **Dispositivos** | Codec 8, humedad, batería, puerta (imán) y movimiento. Alta de sensor que no se cierra sin una lectura real. Un IMEI en dos sitios da aviso |
| **Posición** | Un remolque sin GPS toma la del GPS que oye su sensor, marcada como derivada |
| **Avisos** | Correo con reintentos y sin repetir. «Sin datos» y agrupación por causa |
| **Cuentas** | Segundo factor para administrar y exportar. Pantalla para ver y cerrar sesiones |
| **Cliente** | Alta con identidad verificada **antes** de activar el servicio ([detalle legal](SEGURIDAD.md#7-datos-personales-y-obligaciones-en-argelia)) |
| **Operación** | Segundo servidor, copia diaria, restauración ensayada, vigilancia externa |
| **Correcciones** | Mover lecturas si un sensor se vinculó al activo equivocado. Ver de qué bytes sale una cifra |

**Está hecho cuando** pasan 30 días seguidos sin perder un dato confirmado, con una restauración ensayada y un usuario que atiende una alerta sin ayuda.

---

## 5. Vendible

Histórico con periodos, viajes, geocercas, informes PDF y Excel con los huecos a la vista, exportación para ARPCE y perfil farmacia (5 años de temperatura).

**Está hecho cuando** un cliente que paga acepta el informe como prueba de lo que pasó.

---

## 6. Fuera, hasta que alguien lo pague

Vídeo y micrófono (**prohibidos** por el pliego argelino), corte de motor, app nativa, marca blanca, distribuidores activos, otros fabricantes de GPS, inteligencia artificial, más de un país.

No se usa la etiqueta «EN 12830»: este sensor no la tiene demostrada.

---

## 7. Límites de calidad

| Medida | Límite | Estado |
|---|---|---|
| Datos confirmados perdidos | 0 | Probado con simulador |
| Datos de otra empresa visibles | 0 | Probado en la base |
| Avisos falsos por una caída nuestra | 0 | Probado en el motor de reglas |
| Lista visible a 1 Mbit/s | 3 s | Decidido sin probar |
| Código inicial, sin mapa | 150 KB comprimidos | Decidido sin probar |
| Puesta al día tras 2 h de corte | 15 min | Calculado hasta 5.600 equipos |
