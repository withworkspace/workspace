import json
import socket
import sqlite3
import subprocess
import sys
import uuid
from pathlib import Path

import pytest

from app.service import serve

ROOT = Path(__file__).parent.parent


@pytest.fixture(scope="session")
def template(tmp_path_factory):
    """The template database, built once by the migration tool."""
    path = tmp_path_factory.mktemp("template") / "template.db"
    subprocess.run([sys.executable, "-m", "app.migrate", str(path)], cwd=ROOT, check=True)
    return path


@pytest.fixture(scope="session")
def server(template, tmp_path_factory):
    server = serve(template, tmp_path_factory.mktemp("clones"))
    yield server
    server.shutdown()


@pytest.fixture
def db(server):
    """A database of the test's own, cloned from the template."""
    with socket.create_connection(server.server_address) as conn:
        conn.sendall(f"{uuid.uuid4().hex}\n".encode())
        path = conn.makefile().readline().strip()
    db = sqlite3.connect(path)
    yield db
    db.close()


@pytest.fixture(scope="session")
def rates():
    with open(ROOT / "data" / "rates.json") as f:
        return json.load(f)
