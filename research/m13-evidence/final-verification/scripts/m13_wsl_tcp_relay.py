#!/usr/bin/env python3
"""Test-only TCP relay: exposes WSL loopback panel to the Windows host browser
without changing the product's loopback-only panel listener."""
import socket
import sys
import threading

listen_host, listen_port, target_host, target_port = (
    sys.argv[1], int(sys.argv[2]), sys.argv[3], int(sys.argv[4])
)


def pipe(src, dst):
    try:
        while True:
            data = src.recv(65536)
            if not data:
                break
            dst.sendall(data)
    except Exception:
        pass
    finally:
        try:
            dst.shutdown(socket.SHUT_WR)
        except Exception:
            pass


def handle(client):
    try:
        upstream = socket.create_connection((target_host, target_port), timeout=10)
    except Exception:
        client.close()
        return
    threading.Thread(target=pipe, args=(client, upstream), daemon=True).start()
    threading.Thread(target=pipe, args=(upstream, client), daemon=True).start()


srv = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
srv.bind((listen_host, listen_port))
srv.listen(128)
print("relay listening %s:%d -> %s:%d" % (listen_host, listen_port, target_host, target_port), flush=True)
while True:
    conn, _ = srv.accept()
    threading.Thread(target=handle, args=(conn,), daemon=True).start()
