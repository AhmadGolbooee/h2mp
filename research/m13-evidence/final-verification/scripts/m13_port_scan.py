#!/usr/bin/env python3
"""Full TCP connect scan for the isolated TLS posture target."""
import asyncio
import json
import socket
import sys

host = sys.argv[1]

async def probe(port, sem):
    async with sem:
        try:
            fut = asyncio.open_connection(host, port)
            reader, writer = await asyncio.wait_for(fut, timeout=0.4)
            writer.close()
            try:
                await writer.wait_closed()
            except Exception:
                pass
            return port
        except Exception:
            return None

async def main():
    sem = asyncio.Semaphore(800)
    tasks = [asyncio.create_task(probe(p, sem)) for p in range(1, 65536)]
    open_ports = []
    for t in asyncio.as_completed(tasks):
        p = await t
        if p is not None:
            open_ports.append(p)
    print(json.dumps({"host": host, "open_tcp_ports": sorted(open_ports)}))

asyncio.run(main())
