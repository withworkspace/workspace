import sqlite3


def total_in(db: sqlite3.Connection, rates: dict[str, float], currency: str) -> float:
    (gross,) = db.execute("SELECT coalesce(sum(gross), 0) FROM orders").fetchone()
    return round(gross * rates[currency], 2)
