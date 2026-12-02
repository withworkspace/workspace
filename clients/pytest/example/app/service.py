"""A stand-in for a database server: asked over a socket, it clones the template for one test."""

import shutil
import socketserver
import threading
from pathlib import Path


def serve(template: Path, into: Path):
    class Clone(socketserver.StreamRequestHandler):
        def handle(self):
            name = self.rfile.readline().decode().strip()
            to = into / f"{name}.db"
            shutil.copyfile(template, to)
            self.wfile.write(f"{to}\n".encode())

    server = socketserver.ThreadingTCPServer(("127.0.0.1", 0), Clone)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server
