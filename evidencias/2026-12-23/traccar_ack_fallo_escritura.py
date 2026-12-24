# /// script
# requires-python = ">=3.12"
# dependencies = []
# ///
"""Variante: la base responde pero rechaza la escritura (equivale a disco lleno o solo lectura).

Uso: uv run traccar_ack_fallo_escritura.py <puerto_teltonika> <dsn_psql>
Lee el ACK con espera larga y vacía el socket antes de cada envío para no atribuir un ACK atrasado.
"""
import socket, struct, subprocess, sys, time
import pathlib, sys; sys.path.insert(0, str(pathlib.Path(__file__).parents[2] / "contratos/json"))
from teltonika_codec8e import login, packet, typical_record

port, dsn = int(sys.argv[1]), sys.argv[2]


def sql(q):
    r = subprocess.run(["psql", dsn, "-Atc", q], capture_output=True, text=True); return (r.stdout + r.stderr).strip()


def send(s, rec, wait=120):
    s.setblocking(False)
    try:
        print("   (ACK atrasado encontrado:", s.recv(64).hex(), ")")
    except BlockingIOError:
        pass
    s.setblocking(True); s.settimeout(wait); t = time.time(); s.sendall(packet([rec]))
    try:
        d = s.recv(4); return struct.unpack(">I", d)[0] if len(d) == 4 else d.hex(), round(time.time() - t, 2)
    except socket.timeout:
        return "SIN ACK", round(time.time() - t, 2)


s = socket.create_connection(("127.0.0.1", port), 10); s.sendall(login("352093081452251")); s.settimeout(40)
print("login ->", s.recv(1).hex()); now = int(time.time() * 1000)
print("R1 (escritura normal)    ack, seg:", send(s, typical_record(now - 60000, 3.05, 36.70))); time.sleep(4)
print("filas:", sql("select count(*) from tc_positions"))
print(sql("""create function no_escribir() returns trigger language plpgsql as $$ begin raise exception 'disco lleno (simulado)'; end $$;
create trigger t_no before insert on tc_positions for each row execute function no_escribir();"""))
print("R2 (escritura rechazada) ack, seg:", send(s, typical_record(now - 30000, 3.06, 36.71))); time.sleep(6)
print(sql("drop trigger t_no on tc_positions; drop function no_escribir();")); time.sleep(10)
print("filas 10 s despues de reparar:", sql("select count(*) from tc_positions"))
print("R3 (escritura normal)    ack, seg:", send(s, typical_record(now, 3.07, 36.72))); time.sleep(5)
print("filas finales:", sql("select count(*) from tc_positions"), "(esperadas 3 si no hubo perdida)")
