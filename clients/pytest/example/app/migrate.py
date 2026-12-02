"""Builds a database from migrations/*.sql, in order: python -m app.migrate <file>.

Run as a process of its own, as a migration tool is: what it reads is
nothing the tests' own process sees.
"""

import sqlite3
import sys
from pathlib import Path

db = sqlite3.connect(sys.argv[1])
for sql in sorted(Path("migrations").glob("*.sql")):
    db.executescript(sql.read_text())
db.commit()
