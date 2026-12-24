# /// script
# requires-python = ">=3.12"
# dependencies = []
# ///
"""¿Confirma (ACK) Traccar un registro que no ha podido guardar?

Uso: uv run traccar_ack_test.py <puerto_teltonika> <comando_parar_pg> <comando_arrancar_pg> <dsn_psql> [segundos_caida]
Resultados del 23-12-2026 en resultados_pruebas.md
"""
import socket, struct, subprocess, sys, time
import pathlib, sys; sys.path.insert(0, str(pathlib.Path(__file__).parents[2] / "contratos/json"))
from teltonika_codec8e import login, packet, typical_record

port, stop, start, dsn = int(sys.argv[1]), sys.argv[2], sys.argv[3], sys.argv[4]
outage = int(sys.argv[5]) if len(sys.argv) > 5 else 5


def count():
    r = subprocess.run(["psql", dsn, "-Atc", "select count(*) from tc_positions"], capture_output=True, text=True)
    return r.stdout.strip() or r.stderr.strip()[:100]


def send(sock, rec, wait=100):
    sock.setblocking(False)  # vaciar ACK atrasados para no atribuirlos al registro siguiente
    try:
        print("   (ACK atrasado encontrado:", sock.recv(64).hex(), ")")
    except BlockingIOError:
        pass
    sock.setblocking(True); t = time.time(); sock.settimeout(wait); sock.sendall(packet([rec]))
    try:
        d = sock.recv(4)
        return (struct.unpack(">I", d)[0] if len(d) == 4 else d.hex()), round(time.time() - t, 2)
    except socket.timeout:
        return "SIN ACK", round(time.time() - t, 2)


s = socket.create_connection(("127.0.0.1", port), 10)
s.sendall(login("352093081452251")); s.settimeout(40); print("login ->", s.recv(1).hex())
now = int(time.time() * 1000)
print("filas antes:", count())
print("R1 (DB activa)  ack, seg:", send(s, typical_record(now - 60000, 3.05, 36.70))); time.sleep(4)
print("filas tras R1:", count())
subprocess.run(stop, shell=True, capture_output=True); print(f"-- PostgreSQL DETENIDO {outage} s --")
print("R2 (DB caida)   ack, seg:", send(s, typical_record(now - 30000, 3.06, 36.71)))
time.sleep(outage); subprocess.run(start, shell=True, capture_output=True); print("-- PostgreSQL ARRANCADO --")
time.sleep(45); print("filas 45 s despues de volver la DB:", count())
try:
    print("R3 (DB de nuevo activa) ack, seg:", send(s, typical_record(now, 3.07, 36.72))); time.sleep(5)
except OSError as e:
    print("R3: conexion cerrada:", e)
print("filas finales:", count(), "(esperadas 3 si no hubo perdida)")
