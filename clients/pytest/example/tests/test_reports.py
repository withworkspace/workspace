from app.orders import add_order
from app.reports import total_in


def test_total_in_another_currency(db, rates):
    add_order(db, "ana", 100)
    assert total_in(db, rates, "eur") == 138.0


def test_total_of_nothing(db, rates):
    assert total_in(db, rates, "usd") == 0
