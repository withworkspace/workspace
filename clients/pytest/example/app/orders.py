import sqlite3

from app.pricing import with_tax


def add_order(db: sqlite3.Connection, customer: str, net: float) -> int:
    cur = db.execute("INSERT INTO orders (customer, net, gross) VALUES (?, ?, ?)", (customer, net, with_tax(net)))
    db.commit()
    return cur.lastrowid


def orders_of(db: sqlite3.Connection, customer: str) -> list[tuple]:
    return db.execute("SELECT net, gross FROM orders WHERE customer = ? ORDER BY id", (customer,)).fetchall()
